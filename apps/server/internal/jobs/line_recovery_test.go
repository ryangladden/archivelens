package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var skewedLine = RelativePolygon{{0.1, 0.15}, {0.8, 0.2}, {0.77, 0.28}, {0.08, 0.23}}

type lineRecoveryTestStore struct {
	source        LineRecoverySource
	sourceErr     error
	confirmErr    error
	confirmed     bool
	confirmedLine RecoveredLineInput
	result        RecoveredLineResult
	draft         LinePreviewResult
	draftInput    LinePreviewInput
	draftCreated  bool
	draftsErr     error
	deleteErr     error
	claimed       *LineOCRDraft
	finishedText  string
	finishRetry   bool
	finishErr     error
}

func (s *lineRecoveryTestStore) RecoverySource(context.Context, uuid.UUID, uuid.UUID, int) (LineRecoverySource, error) {
	return s.source, s.sourceErr
}

func (s *lineRecoveryTestStore) CreateLineOCRDraft(_ context.Context, _, _ uuid.UUID, _ LineRecoverySource, input LinePreviewInput) (LinePreviewResult, error) {
	s.draftCreated = true
	s.draftInput = input
	return s.draft, nil
}
func (s *lineRecoveryTestStore) ListLineOCRDrafts(context.Context, uuid.UUID, uuid.UUID) ([]LinePreviewResult, error) {
	return []LinePreviewResult{s.draft}, s.draftsErr
}
func (s *lineRecoveryTestStore) DeleteLineOCRDraft(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return s.deleteErr
}
func (s *lineRecoveryTestStore) ClaimLineOCRDraft(context.Context) (*LineOCRDraft, error) {
	return s.claimed, nil
}
func (s *lineRecoveryTestStore) FinishLineOCRDraft(_ context.Context, _, _ uuid.UUID, content string, retryable bool) error {
	s.finishedText, s.finishRetry = content, retryable
	return s.finishErr
}

func (s *lineRecoveryTestStore) ConfirmRecoveredLine(_ context.Context, _, _ uuid.UUID, input RecoveredLineInput) (RecoveredLineResult, error) {
	s.confirmed = true
	s.confirmedLine = input
	return s.result, s.confirmErr
}

type lineRecoveryTestWorker struct {
	text   string
	called bool
	err    error
}

func (w *lineRecoveryTestWorker) TranscribeLine(context.Context, string, RelativePolygon) (string, error) {
	w.called = true
	return w.text, w.err
}

func TestRecoveredLinePolygonValidation(t *testing.T) {
	if !validRelativePolygon(skewedLine) {
		t.Fatal("valid skewed line was rejected")
	}
	for name, polygon := range map[string]RelativePolygon{
		"outside":   {{-0.1, 0.1}, {0.8, 0.1}, {0.8, 0.2}, {0.1, 0.2}},
		"tiny":      {{0.1, 0.1}, {0.101, 0.1}, {0.101, 0.101}, {0.1, 0.101}},
		"collinear": {{0.1, 0.1}, {0.2, 0.1}, {0.3, 0.1}, {0.4, 0.1}},
	} {
		if validRelativePolygon(polygon) {
			t.Fatalf("%s polygon was accepted", name)
		}
	}
}

func TestRecoveredLinePolygonAcceptsAnyCornerOrder(t *testing.T) {
	unordered := RelativePolygon{skewedLine[2], skewedLine[0], skewedLine[3], skewedLine[1]}
	ordered, ok := normalizeRelativePolygon(unordered)
	if !ok || ordered != skewedLine {
		t.Fatalf("unordered corners were not normalized: %+v", ordered)
	}
}

func TestRecoveredLineDraftAccessFailuresPropagate(t *testing.T) {
	store := &lineRecoveryTestStore{draftsErr: ErrForbidden, deleteErr: ErrNotFound}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, &jobTestQueue{})
	if _, err := service.Drafts(context.Background(), uuid.New(), uuid.New()); !errors.Is(err, ErrForbidden) {
		t.Fatalf("draft list authorization failure was lost: %v", err)
	}
	if err := service.DeleteDraft(context.Background(), uuid.New(), uuid.New(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("draft deletion scope failure was lost: %v", err)
	}
}

func TestRecoveredLinePolygonRejectsUnexpectedCorners(t *testing.T) {
	for _, body := range []string{
		`[[0.1,0.1],[0.8,0.1],[0.8,0.2],[0.1,0.2],[0.2,0.2]]`,
		`[[0.1,0.1,0.3],[0.8,0.1],[0.8,0.2],[0.1,0.2]]`,
		`null`,
	} {
		var polygon RelativePolygon
		if err := json.Unmarshal([]byte(body), &polygon); err == nil {
			t.Fatalf("unexpected polygon shape accepted: %s", body)
		}
	}
}

func TestRecoveredLinePreviewRequiresAccessBeforeWorkerCall(t *testing.T) {
	store := &lineRecoveryTestStore{sourceErr: ErrForbidden}
	worker := &lineRecoveryTestWorker{text: "Dear Ada"}
	service := NewLineRecoveryService(store, &jobTestStorage{}, worker, &jobTestQueue{})
	_, err := service.Preview(context.Background(), uuid.New(), uuid.New(), LinePreviewInput{PageNumber: 1, Polygon: skewedLine})
	if !errors.Is(err, ErrForbidden) || worker.called {
		t.Fatalf("unauthorized preview called worker: err=%v called=%t", err, worker.called)
	}
}

func TestRecoveredLinePreviewReturnsDraftWithoutSaving(t *testing.T) {
	versionID := uuid.New()
	store := &lineRecoveryTestStore{source: LineRecoverySource{TranscriptionVersionID: versionID, ObjectKey: "documents/source.png"}, draft: LinePreviewResult{ID: uuid.New(), TranscriptionVersionID: versionID, State: "queued"}}
	worker := &lineRecoveryTestWorker{text: "  Dear Ada  "}
	service := NewLineRecoveryService(store, &jobTestStorage{}, worker, &jobTestQueue{})
	result, err := service.Preview(context.Background(), uuid.New(), uuid.New(), LinePreviewInput{PageNumber: 1, Polygon: skewedLine})
	if err != nil || result.State != "queued" || result.TranscriptionVersionID != versionID || store.confirmed || worker.called || !store.draftCreated {
		t.Fatalf("preview changed durable text or returned the wrong draft: %+v, %v", result, err)
	}
}

func TestRecoveredLineWorkerCompletesQueuedDraft(t *testing.T) {
	store := &lineRecoveryTestStore{claimed: &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: uuid.New(), Polygon: skewedLine}, ObjectKey: "source.png", AttemptID: uuid.New()}}
	worker := &lineRecoveryTestWorker{text: " Dear Ada "}
	service := NewLineRecoveryService(store, &jobTestStorage{}, worker, &jobTestQueue{})
	processed, err := service.ProcessNextDraft(context.Background())
	if err != nil || !processed || !worker.called || store.finishedText != "Dear Ada" || store.finishRetry {
		t.Fatalf("queued draft was not completed: %v, %+v", err, store)
	}
}

func TestRecoveredLineDraftPersistenceFailuresIdentifyAttempt(t *testing.T) {
	for _, worker := range []*lineRecoveryTestWorker{{text: "Dear Ada"}, {err: ErrLineOCRUnavailable}} {
		cause := errors.New("private database detail")
		claimed := &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: uuid.New(), Polygon: skewedLine}, ObjectKey: "source.png", AttemptID: uuid.New()}
		store := &lineRecoveryTestStore{claimed: claimed, finishErr: cause}
		service := NewLineRecoveryService(store, &jobTestStorage{}, worker, &jobTestQueue{})
		processed, err := service.ProcessNextDraft(context.Background())
		var persistenceErr *LineDraftPersistenceError
		if !processed || !errors.Is(err, cause) || !errors.As(err, &persistenceErr) || persistenceErr.DraftID != claimed.ID || persistenceErr.AttemptID != claimed.AttemptID {
			t.Fatalf("draft persistence failure lost attempt: processed=%t err=%v", processed, err)
		}
	}
}

func TestRecoveredLineWorkerFailsEmptyDraftWithoutRetry(t *testing.T) {
	store := &lineRecoveryTestStore{claimed: &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: uuid.New(), Polygon: skewedLine}, ObjectKey: "source.png", AttemptID: uuid.New()}}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{text: "  "}, &jobTestQueue{})
	processed, err := service.ProcessNextDraft(context.Background())
	if err != nil || !processed || store.finishedText != "" || store.finishRetry {
		t.Fatalf("empty OCR draft was retried or stored: %v, %+v", err, store)
	}
}

func TestRecoveredLineWorkerRetriesUnavailableProvider(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	store := &lineRecoveryTestStore{claimed: &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: uuid.New(), Polygon: skewedLine}, ObjectKey: "source.png", AttemptID: uuid.New()}}
	cause := diagnostics.At(errors.New("private provider detail"))
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{err: errors.Join(ErrLineOCRUnavailable, cause)}, &jobTestQueue{})
	processed, err := service.ProcessNextDraft(context.Background())
	if err != nil || !processed || store.finishedText != "" || !store.finishRetry {
		t.Fatalf("provider failure was not queued for bounded retry: %v, %+v", err, store)
	}
	for _, wanted := range []string{store.claimed.ID.String(), store.claimed.AttemptID.String(), "worker_unavailable", "cause_origin", "line_recovery_test.go"} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("missing %q from line OCR failure log: %s", wanted, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private provider detail") || strings.Contains(logs.String(), "source.png") {
		t.Fatalf("line OCR failure log exposed private details: %s", logs.String())
	}
}

func TestRecoveredLineDraftRequiresValidID(t *testing.T) {
	store := &lineRecoveryTestStore{}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, &jobTestQueue{})
	_, err := service.Confirm(context.Background(), uuid.New(), uuid.New(), RecoveredLineInput{
		TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "Dear Ada", DraftID: &uuid.Nil,
	})
	if !errors.Is(err, ErrInvalidLine) || store.confirmed {
		t.Fatalf("invalid draft ID reached storage: %v", err)
	}
}

func TestRecoveredLineConfirmQueuesSegmentationAndPreservesDurableWrite(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "segmentation"}
	store := &lineRecoveryTestStore{result: RecoveredLineResult{SpanID: uuid.New(), SegmentationJob: &queued}}
	queue := &jobTestQueue{queueErr: diagnostics.At(errors.New("private queue detail"))}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, queue)
	requestID := uuid.New().String()
	ctx := diagnostics.WithRequestID(context.Background(), requestID)
	result, err := service.Confirm(ctx, uuid.New(), queued.DocumentID, RecoveredLineInput{
		TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "  Dear Ada  ",
	})
	if err != nil || !store.confirmed || store.confirmedLine.Content != "Dear Ada" ||
		!result.SegmentationDispatchDeferred || len(queue.allQueued) != 1 {
		t.Fatalf("confirmed line or deferred queue was lost: %+v, %v", result, err)
	}
	for _, wanted := range []string{requestID, queued.DocumentID.String(), queued.JobID.String(), queued.AttemptID.String(), "cause_origin", "line_recovery_test.go"} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("missing %q from deferred dispatch log: %s", wanted, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private queue detail") || strings.Contains(logs.String(), "Dear Ada") {
		t.Fatalf("deferred dispatch log exposed private content: %s", logs.String())
	}
}

func TestRecoveredLineInvalidAndStaleInputsDoNotQueue(t *testing.T) {
	queue := &jobTestQueue{}
	store := &lineRecoveryTestStore{confirmErr: ErrInvalidState}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, queue)
	input := RecoveredLineInput{TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "Dear Ada"}
	input.Polygon[0][0] = -1
	if _, err := service.Confirm(context.Background(), uuid.New(), uuid.New(), input); !errors.Is(err, ErrInvalidLine) || store.confirmed {
		t.Fatalf("invalid polygon reached store: %v", err)
	}
	input.Polygon = skewedLine
	if _, err := service.Confirm(context.Background(), uuid.New(), uuid.New(), input); !errors.Is(err, ErrInvalidState) || len(queue.allQueued) != 0 {
		t.Fatalf("stale version queued segmentation: %v", err)
	}
}

func TestRecoveredLineConfirmRejectsUnauthorizedUserWithoutQueueing(t *testing.T) {
	queue := &jobTestQueue{}
	store := &lineRecoveryTestStore{confirmErr: ErrForbidden}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, queue)
	_, err := service.Confirm(context.Background(), uuid.New(), uuid.New(), RecoveredLineInput{
		TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "Dear Ada",
	})
	if !errors.Is(err, ErrForbidden) || len(queue.allQueued) != 0 {
		t.Fatalf("unauthorized addition queued work: %v", err)
	}
}

func TestRecoveredLineDuplicateConfirmationDoesNotQueueAnotherJob(t *testing.T) {
	queue := &jobTestQueue{}
	store := &lineRecoveryTestStore{result: RecoveredLineResult{SpanID: uuid.New(), AlreadyExists: true}}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, queue)
	result, err := service.Confirm(context.Background(), uuid.New(), uuid.New(), RecoveredLineInput{
		TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "Dear Ada",
	})
	if err != nil || !result.AlreadyExists || len(queue.allQueued) != 0 {
		t.Fatalf("duplicate confirmation queued work: %+v, %v", result, err)
	}
}
