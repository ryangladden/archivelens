package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var (
	ErrInvalidLine        = errors.New("invalid recovered line")
	ErrLineExists         = errors.New("a recovered line already exists at this position")
	ErrLineOCRUnavailable = errors.New("line OCR unavailable")
	ErrLineDraftLimit     = errors.New("too many line OCR drafts")
)

// LineDraftPersistenceError identifies a draft whose completion could not be saved.
type LineDraftPersistenceError struct {
	DraftID   uuid.UUID
	AttemptID uuid.UUID
	Err       error
}

func (e *LineDraftPersistenceError) Error() string { return "line OCR draft completion failed" }
func (e *LineDraftPersistenceError) Unwrap() error { return e.Err }

// RelativePolygon accepts corners in any click order. Normalize before storage or OCR.
type RelativePolygon [4][2]float64

func (polygon *RelativePolygon) UnmarshalJSON(data []byte) error {
	var points [][]float64
	if err := json.Unmarshal(data, &points); err != nil {
		return err
	}
	if len(points) != 4 {
		return ErrInvalidLine
	}
	for index, point := range points {
		if len(point) != 2 {
			return ErrInvalidLine
		}
		polygon[index] = [2]float64{point[0], point[1]}
	}
	return nil
}

type LinePreviewInput struct {
	PageNumber int             `json:"page_number"`
	Polygon    RelativePolygon `json:"polygon"`
}

type LinePreviewResult struct {
	ID                     uuid.UUID       `json:"id"`
	TranscriptionVersionID uuid.UUID       `json:"transcription_version_id"`
	PageNumber             int             `json:"page_number"`
	Polygon                RelativePolygon `json:"polygon"`
	State                  string          `json:"state"`
	Text                   string          `json:"text,omitempty"`
}

type RecoveredLineInput struct {
	TranscriptionVersionID uuid.UUID       `json:"transcription_version_id"`
	PageNumber             int             `json:"page_number"`
	Polygon                RelativePolygon `json:"polygon"`
	Content                string          `json:"content"`
	AfterSpanID            *uuid.UUID      `json:"after_span_id,omitempty"`
	DraftID                *uuid.UUID      `json:"draft_id,omitempty"`
}

type RecoveredLineResult struct {
	SpanID                       uuid.UUID  `json:"span_id"`
	AlreadyExists                bool       `json:"already_exists,omitempty"`
	SegmentationJob              *QueuedJob `json:"segmentation_job,omitempty"`
	SegmentationDispatchDeferred bool       `json:"segmentation_dispatch_deferred,omitempty"`
}

type LineRecoverySource struct {
	TranscriptionVersionID uuid.UUID
	ObjectKey              string
}

type LineOCRDraft struct {
	LinePreviewResult
	ObjectKey string
	AttemptID uuid.UUID
}

type LineRecoveryStore interface {
	RecoverySource(context.Context, uuid.UUID, uuid.UUID, int) (LineRecoverySource, error)
	CreateLineOCRDraft(context.Context, uuid.UUID, uuid.UUID, LineRecoverySource, LinePreviewInput) (LinePreviewResult, error)
	ListLineOCRDrafts(context.Context, uuid.UUID, uuid.UUID) ([]LinePreviewResult, error)
	DeleteLineOCRDraft(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	ClaimLineOCRDraft(context.Context) (*LineOCRDraft, error)
	FinishLineOCRDraft(context.Context, uuid.UUID, uuid.UUID, string, bool) error
	ConfirmRecoveredLine(context.Context, uuid.UUID, uuid.UUID, RecoveredLineInput) (RecoveredLineResult, error)
}

type LineOCR interface {
	TranscribeLine(context.Context, string, RelativePolygon) (string, error)
}

type LineRecoveryService struct {
	store   LineRecoveryStore
	storage Storage
	worker  LineOCR
	queue   Queue
}

func NewLineRecoveryService(store LineRecoveryStore, storage Storage, worker LineOCR, queue Queue) *LineRecoveryService {
	return &LineRecoveryService{store: store, storage: storage, worker: worker, queue: queue}
}

func normalizeRelativePolygon(polygon RelativePolygon) (RelativePolygon, bool) {
	for _, point := range polygon {
		for _, coordinate := range point {
			if math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || coordinate < 0 || coordinate > 1 {
				return polygon, false
			}
		}
	}
	centerX, centerY := 0.0, 0.0
	for _, point := range polygon {
		centerX += point[0]
		centerY += point[1]
	}
	centerX /= 4
	centerY /= 4
	sort.Slice(polygon[:], func(i, j int) bool {
		return math.Atan2(polygon[i][1]-centerY, polygon[i][0]-centerX) < math.Atan2(polygon[j][1]-centerY, polygon[j][0]-centerX)
	})
	start := 0
	for i := 1; i < 4; i++ {
		if polygon[i][0]+polygon[i][1] < polygon[start][0]+polygon[start][1] {
			start = i
		}
	}
	var ordered RelativePolygon
	for i := range ordered {
		ordered[i] = polygon[(start+i)%4]
	}
	var signedArea float64
	var winding float64
	for index := range ordered {
		current, next, following := ordered[index], ordered[(index+1)%4], ordered[(index+2)%4]
		signedArea += current[0]*next[1] - next[0]*current[1]
		cross := (next[0]-current[0])*(following[1]-next[1]) - (next[1]-current[1])*(following[0]-next[0])
		if math.Abs(cross) < 1e-8 || (winding != 0 && cross*winding < 0) {
			return ordered, false
		}
		winding = cross
	}
	area := math.Abs(signedArea) / 2
	return ordered, signedArea > 0 && area >= 0.00001 && area <= 0.5
}

func validRelativePolygon(polygon RelativePolygon) bool {
	_, ok := normalizeRelativePolygon(polygon)
	return ok
}

func validRecoveredLine(input RecoveredLineInput) bool {
	return input.TranscriptionVersionID != uuid.Nil && input.PageNumber > 0 && validRelativePolygon(input.Polygon) &&
		strings.TrimSpace(input.Content) != "" && len([]rune(input.Content)) <= 2000 &&
		(input.AfterSpanID == nil || *input.AfterSpanID != uuid.Nil) && (input.DraftID == nil || *input.DraftID != uuid.Nil)
}

func (s *LineRecoveryService) Preview(ctx context.Context, userID, documentID uuid.UUID, input LinePreviewInput) (LinePreviewResult, error) {
	ordered, ok := normalizeRelativePolygon(input.Polygon)
	if input.PageNumber < 1 || !ok {
		return LinePreviewResult{}, ErrInvalidLine
	}
	input.Polygon = ordered
	source, err := s.store.RecoverySource(ctx, userID, documentID, input.PageNumber)
	if err != nil {
		return LinePreviewResult{}, err
	}
	return s.store.CreateLineOCRDraft(ctx, userID, documentID, source, input)
}

func (s *LineRecoveryService) Drafts(ctx context.Context, userID, documentID uuid.UUID) ([]LinePreviewResult, error) {
	return s.store.ListLineOCRDrafts(ctx, userID, documentID)
}

func (s *LineRecoveryService) DeleteDraft(ctx context.Context, userID, documentID, draftID uuid.UUID) error {
	return s.store.DeleteLineOCRDraft(ctx, userID, documentID, draftID)
}

func (s *LineRecoveryService) ProcessNextDraft(ctx context.Context) (bool, error) {
	draft, err := s.store.ClaimLineOCRDraft(ctx)
	if err != nil || draft == nil {
		return false, err
	}
	url, _, err := s.storage.PresignInternalGet(ctx, draft.ObjectKey)
	if err != nil {
		err = diagnostics.At(err)
	}
	if err == nil {
		var content string
		content, err = s.worker.TranscribeLine(ctx, url, draft.Polygon)
		content = strings.TrimSpace(content)
		if err == nil && (content == "" || len([]rune(content)) > 2000) {
			err = ErrInvalidArtifact
		}
		if err == nil {
			err = s.store.FinishLineOCRDraft(ctx, draft.ID, draft.AttemptID, content, false)
			if err != nil {
				return true, &LineDraftPersistenceError{DraftID: draft.ID, AttemptID: draft.AttemptID, Err: err}
			}
			return true, nil
		}
	}
	finishErr := s.store.FinishLineOCRDraft(ctx, draft.ID, draft.AttemptID, "", !errors.Is(err, ErrInvalidArtifact))
	if finishErr != nil {
		return true, &LineDraftPersistenceError{DraftID: draft.ID, AttemptID: draft.AttemptID, Err: finishErr}
	}
	failureCode := "storage_unavailable"
	if errors.Is(err, ErrInvalidArtifact) {
		failureCode = "no_readable_text"
	} else if errors.Is(err, ErrLineOCRUnavailable) {
		failureCode = "worker_unavailable"
	}
	var workerFailure *diagnostics.WorkerHTTPFailure
	if errors.As(err, &workerFailure) {
		audit := log.Logger.Level(zerolog.TraceLevel)
		var event *zerolog.Event
		if errors.Is(err, ErrInvalidArtifact) {
			event = audit.Warn()
		} else {
			event = audit.Error()
		}
		event = event.Str("event", "operational_failure").Str("operation", "transcribe_line").Str("draft_id", draft.ID.String()).Str("attempt_id", draft.AttemptID.String()).
			Str("failure_code", failureCode).Str("worker_category", workerFailure.Category).Bool("retryable", !errors.Is(err, ErrInvalidArtifact)).
			Str("cause_origin", diagnostics.Location(err)).Str("cause_type", diagnostics.CauseType(err))
		if workerFailure.Status != 0 {
			event = event.Int("worker_http_status", workerFailure.Status)
		}
		if id := diagnostics.ValidRequestID(ctx); id != "" {
			event = event.Str("request_id", id)
		}
		event.Msg("line OCR draft attempt failed")
	} else {
		// The attempt outcome has already been saved; no HTTP request owns this event.
		// Missing readable text is terminal, while presign/storage failure remains retryable.
		audit := log.Logger.Level(zerolog.TraceLevel)
		var event *zerolog.Event
		if errors.Is(err, ErrInvalidArtifact) {
			event = audit.Warn()
		} else {
			event = audit.Error()
		}
		event = event.Str("event", "operational_failure").Str("operation", "prepare_line_source").
			Str("draft_id", draft.ID.String()).Str("attempt_id", draft.AttemptID.String()).Str("failure_code", failureCode).
			Bool("retryable", !errors.Is(err, ErrInvalidArtifact)).
			Str("cause_origin", diagnostics.Location(err)).Str("cause_type", diagnostics.CauseType(err))
		if id := diagnostics.ValidRequestID(ctx); id != "" {
			event = event.Str("request_id", id)
		}
		event.Msg("line OCR draft attempt failed")
	}
	return true, nil
}

func (s *LineRecoveryService) Confirm(ctx context.Context, userID, documentID uuid.UUID, input RecoveredLineInput) (RecoveredLineResult, error) {
	if !validRecoveredLine(input) {
		return RecoveredLineResult{}, ErrInvalidLine
	}
	input.Content = strings.TrimSpace(input.Content)
	input.Polygon, _ = normalizeRelativePolygon(input.Polygon)
	result, err := s.store.ConfirmRecoveredLine(ctx, userID, documentID, input)
	if err != nil {
		return RecoveredLineResult{}, err
	}
	if result.SegmentationJob != nil {
		if err := s.queue.EnqueueJob(ctx, *result.SegmentationJob); err != nil {
			result.SegmentationDispatchDeferred = true
			logDeferredQueueDispatch(ctx, documentID, *result.SegmentationJob, diagnostics.At(err))
		}
	}
	return result, nil
}
