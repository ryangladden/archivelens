package jobs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type fixedFollowupStore struct {
	*jobTestStore
	followups []QueuedJob
}

func (s *fixedFollowupStore) CompleteSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]QueuedJob, error) {
	return s.followups, nil
}

type failNthQueue struct {
	calls  int
	failAt int
	cause  error
	jobs   []QueuedJob
}

func (q *failNthQueue) EnqueueJob(_ context.Context, job QueuedJob) error {
	q.calls++
	q.jobs = append(q.jobs, job)
	if q.calls == q.failAt {
		return q.cause
	}
	return nil
}
func (q *failNthQueue) EnqueueTranscription(ctx context.Context, job QueuedJob) error {
	return q.EnqueueJob(ctx, job)
}

func TestPartialFollowupDispatchRetainsFailedIdentityWithoutServiceDuplicateLog(t *testing.T) {
	var logs bytes.Buffer
	prior := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = prior })
	documentID := uuid.New()
	followups := []QueuedJob{{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "classification", State: "queued"}, {JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "embedding", State: "queued"}}
	cause := errors.New("private redis payload and secret token")
	queue := &failNthQueue{failAt: 2, cause: cause}
	service := NewService(&fixedFollowupStore{jobTestStore: &jobTestStore{}, followups: followups}, nil, queue)
	result, err := service.CompleteSegmentation(context.Background(), documentID, uuid.New(), uuid.New())
	var dispatch *QueueDispatchError
	if len(result) != 2 || queue.calls != 2 || !errors.As(err, &dispatch) || !errors.Is(err, ErrQueueUnavailable) || !errors.Is(err, cause) || dispatch.DocumentID != documentID || dispatch.JobID != followups[1].JobID || dispatch.AttemptID != followups[1].AttemptID || diagnostics.Location(err) == "" {
		t.Fatalf("lost partial dispatch evidence: %+v %v", result, err)
	}
	if logs.Len() != 0 {
		t.Fatalf("service duplicated owning HTTP failure: %s", logs.String())
	}
}

func TestRetryEnqueuePreservesDurableIDsAndFirstQueueOrigin(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "normalization"}
	cause := errors.New("secret redis credentials")
	service := NewService(&jobTestStore{queued: queued}, nil, &failNthQueue{failAt: 1, cause: cause})
	err := service.RetryJob(context.Background(), queued.JobID)
	var dispatch *QueueDispatchError
	if !errors.As(err, &dispatch) || !errors.Is(err, ErrQueueUnavailable) || !errors.Is(err, cause) || dispatch.JobID != queued.JobID || dispatch.AttemptID != queued.AttemptID || dispatch.DocumentID != queued.DocumentID || diagnostics.Location(err) == "" {
		t.Fatalf("retry did not retain durable IDs or origin: %v", err)
	}
}

func TestSavedSuggestionReviewDefersDispatchWithOneSafeEvent(t *testing.T) {
	var logs bytes.Buffer
	prior := log.Logger
	log.Logger = zerolog.New(&logs).Level(zerolog.ErrorLevel)
	t.Cleanup(func() { log.Logger = prior })
	doc := uuid.New()
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: doc, JobType: "segmentation"}
	store := &jobTestStore{reviewResult: SuggestionReviewResult{SegmentationJob: &queued}}
	queue := &failNthQueue{failAt: 1, cause: errors.New("secret queue payload")}
	requestID := uuid.New().String()
	ctx := diagnostics.WithRequestID(context.Background(), requestID)
	result, err := NewService(store, nil, queue).ReviewSuggestion(ctx, uuid.New(), doc, uuid.New(), SuggestionReviewInput{Action: "reject"})
	if err != nil || !result.SegmentationDispatchDeferred || queue.calls != 1 {
		t.Fatalf("saved review lost on enqueue failure: %+v %v", result, err)
	}
	if strings.Count(logs.String(), `"event":"operational_failure"`) != 1 || !strings.Contains(logs.String(), requestID) || !strings.Contains(logs.String(), doc.String()) || !strings.Contains(logs.String(), queued.JobID.String()) || !strings.Contains(logs.String(), queued.AttemptID.String()) || !strings.Contains(logs.String(), `"retryable":true`) || !strings.Contains(logs.String(), `"dispatch_state":"durable_pending"`) || strings.Contains(logs.String(), "secret queue payload") {
		t.Fatalf("deferred dispatch event: %s", logs.String())
	}
}

func TestReconciliationRetainsDistinctFailedCausesAndAttempts(t *testing.T) {
	first, second := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "artifacts"}, QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "transcription"}
	cause := errors.New("private queue password")
	service := NewService(&jobTestStore{pending: []QueuedJob{first, second}}, nil, &jobTestQueue{queueErr: cause})
	err := service.Reconcile(context.Background())
	var dispatch *QueueDispatchError
	if !errors.As(err, &dispatch) || len(dispatch.FailedAttempts) != 2 || !errors.Is(err, cause) {
		t.Fatalf("lost reconciliation failures: %v", err)
	}
	for i, want := range []QueuedJob{first, second} {
		got := dispatch.FailedAttempts[i]
		if got.JobID != want.JobID || got.AttemptID != want.AttemptID || got.DocumentID != want.DocumentID || !errors.Is(got.Cause, cause) || diagnostics.Location(got.Cause) == "" {
			t.Fatalf("failed attempt %d: %+v", i, got)
		}
	}
}
