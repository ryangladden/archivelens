package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

var skewedLine = RelativePolygon{{0.1, 0.15}, {0.8, 0.2}, {0.77, 0.28}, {0.08, 0.23}}

type lineRecoveryTestStore struct {
	source        LineRecoverySource
	sourceErr     error
	confirmErr    error
	confirmed     bool
	confirmedLine RecoveredLineInput
	result        RecoveredLineResult
}

func (s *lineRecoveryTestStore) RecoverySource(context.Context, uuid.UUID, uuid.UUID, int) (LineRecoverySource, error) {
	return s.source, s.sourceErr
}

func (s *lineRecoveryTestStore) ConfirmRecoveredLine(_ context.Context, _, _ uuid.UUID, input RecoveredLineInput) (RecoveredLineResult, error) {
	s.confirmed = true
	s.confirmedLine = input
	return s.result, s.confirmErr
}

type lineRecoveryTestWorker struct {
	text   string
	called bool
}

func (w *lineRecoveryTestWorker) TranscribeLine(context.Context, string, RelativePolygon) (string, error) {
	w.called = true
	return w.text, nil
}

func TestRecoveredLinePolygonValidation(t *testing.T) {
	if !validRelativePolygon(skewedLine) {
		t.Fatal("valid skewed line was rejected")
	}
	for name, polygon := range map[string]RelativePolygon{
		"crossed":  {{0.1, 0.1}, {0.8, 0.2}, {0.1, 0.2}, {0.8, 0.1}},
		"outside":  {{-0.1, 0.1}, {0.8, 0.1}, {0.8, 0.2}, {0.1, 0.2}},
		"tiny":     {{0.1, 0.1}, {0.101, 0.1}, {0.101, 0.101}, {0.1, 0.101}},
		"reversed": {{0.1, 0.1}, {0.1, 0.2}, {0.8, 0.2}, {0.8, 0.1}},
	} {
		if validRelativePolygon(polygon) {
			t.Fatalf("%s polygon was accepted", name)
		}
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
	store := &lineRecoveryTestStore{source: LineRecoverySource{TranscriptionVersionID: versionID, ObjectKey: "documents/source.png"}}
	worker := &lineRecoveryTestWorker{text: "  Dear Ada  "}
	service := NewLineRecoveryService(store, &jobTestStorage{}, worker, &jobTestQueue{})
	result, err := service.Preview(context.Background(), uuid.New(), uuid.New(), LinePreviewInput{PageNumber: 1, Polygon: skewedLine})
	if err != nil || result.Text != "Dear Ada" || result.TranscriptionVersionID != versionID || store.confirmed {
		t.Fatalf("preview changed durable text or returned the wrong draft: %+v, %v", result, err)
	}
}

func TestRecoveredLineConfirmQueuesSegmentationAndPreservesDurableWrite(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "segmentation"}
	store := &lineRecoveryTestStore{result: RecoveredLineResult{SpanID: uuid.New(), SegmentationJob: &queued}}
	queue := &jobTestQueue{queueErr: errors.New("queue unavailable")}
	service := NewLineRecoveryService(store, &jobTestStorage{}, &lineRecoveryTestWorker{}, queue)
	result, err := service.Confirm(context.Background(), uuid.New(), queued.DocumentID, RecoveredLineInput{
		TranscriptionVersionID: uuid.New(), PageNumber: 1, Polygon: skewedLine, Content: "  Dear Ada  ",
	})
	if err != nil || !store.confirmed || store.confirmedLine.Content != "Dear Ada" ||
		!result.SegmentationDispatchDeferred || len(queue.allQueued) != 1 {
		t.Fatalf("confirmed line or deferred queue was lost: %+v, %v", result, err)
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
