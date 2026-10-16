package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var (
	ErrInvalidLine        = errors.New("invalid recovered line")
	ErrLineExists         = errors.New("a recovered line already exists at this position")
	ErrLineOCRUnavailable = errors.New("line OCR unavailable")
)

// RelativePolygon is ordered top-left, top-right, bottom-right, bottom-left.
// Coordinates are relative to the displayed, orientation-corrected page.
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
	TranscriptionVersionID uuid.UUID `json:"transcription_version_id"`
	Text                   string    `json:"text"`
}

type RecoveredLineInput struct {
	TranscriptionVersionID uuid.UUID       `json:"transcription_version_id"`
	PageNumber             int             `json:"page_number"`
	Polygon                RelativePolygon `json:"polygon"`
	Content                string          `json:"content"`
	AfterSpanID            *uuid.UUID      `json:"after_span_id,omitempty"`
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

type LineRecoveryStore interface {
	RecoverySource(context.Context, uuid.UUID, uuid.UUID, int) (LineRecoverySource, error)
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

func validRelativePolygon(polygon RelativePolygon) bool {
	for _, point := range polygon {
		for _, coordinate := range point {
			if math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || coordinate < 0 || coordinate > 1 {
				return false
			}
		}
	}
	var signedArea float64
	var winding float64
	for index := range polygon {
		current, next, following := polygon[index], polygon[(index+1)%4], polygon[(index+2)%4]
		signedArea += current[0]*next[1] - next[0]*current[1]
		cross := (next[0]-current[0])*(following[1]-next[1]) - (next[1]-current[1])*(following[0]-next[0])
		if math.Abs(cross) < 1e-8 || (winding != 0 && cross*winding < 0) {
			return false
		}
		winding = cross
	}
	area := math.Abs(signedArea) / 2
	return signedArea > 0 && area >= 0.00001 && area <= 0.5
}

func validRecoveredLine(input RecoveredLineInput) bool {
	return input.TranscriptionVersionID != uuid.Nil && input.PageNumber > 0 && validRelativePolygon(input.Polygon) &&
		strings.TrimSpace(input.Content) != "" && len([]rune(input.Content)) <= 2000 &&
		(input.AfterSpanID == nil || *input.AfterSpanID != uuid.Nil)
}

func (s *LineRecoveryService) Preview(ctx context.Context, userID, documentID uuid.UUID, input LinePreviewInput) (LinePreviewResult, error) {
	if input.PageNumber < 1 || !validRelativePolygon(input.Polygon) {
		return LinePreviewResult{}, ErrInvalidLine
	}
	source, err := s.store.RecoverySource(ctx, userID, documentID, input.PageNumber)
	if err != nil {
		return LinePreviewResult{}, err
	}
	url, _, err := s.storage.PresignInternalGet(ctx, source.ObjectKey)
	if err != nil {
		return LinePreviewResult{}, diagnostics.At(err)
	}
	content, err := s.worker.TranscribeLine(ctx, url, input.Polygon)
	if err != nil {
		return LinePreviewResult{}, diagnostics.At(err)
	}
	content = strings.TrimSpace(content)
	if content == "" || len([]rune(content)) > 2000 {
		return LinePreviewResult{}, ErrInvalidArtifact
	}
	return LinePreviewResult{TranscriptionVersionID: source.TranscriptionVersionID, Text: content}, nil
}

func (s *LineRecoveryService) Confirm(ctx context.Context, userID, documentID uuid.UUID, input RecoveredLineInput) (RecoveredLineResult, error) {
	if !validRecoveredLine(input) {
		return RecoveredLineResult{}, ErrInvalidLine
	}
	input.Content = strings.TrimSpace(input.Content)
	result, err := s.store.ConfirmRecoveredLine(ctx, userID, documentID, input)
	if err != nil {
		return RecoveredLineResult{}, err
	}
	if result.SegmentationJob != nil {
		if err := s.queue.EnqueueJob(ctx, *result.SegmentationJob); err != nil {
			result.SegmentationDispatchDeferred = true
		}
	}
	return result, nil
}
