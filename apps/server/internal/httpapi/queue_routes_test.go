package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type queueRouteStore struct {
	jobs.Store
	followups []jobs.QueuedJob
	retry     jobs.QueuedJob
}

func (s *queueRouteStore) JobType(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "segmentation", nil
}
func (s *queueRouteStore) CompleteSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]jobs.QueuedJob, error) {
	return s.followups, nil
}
func (s *queueRouteStore) RetryCandidate(context.Context, uuid.UUID) (uuid.UUID, error) {
	return uuid.New(), nil
}
func (s *queueRouteStore) RetryFailed(context.Context, uuid.UUID, uuid.UUID) (jobs.QueuedJob, error) {
	return s.retry, nil
}

type queueRouteQueue struct {
	calls  int
	failAt int
}

func (q *queueRouteQueue) EnqueueJob(context.Context, jobs.QueuedJob) error {
	q.calls++
	if q.calls == q.failAt {
		return errors.New("private queue token and payload")
	}
	return nil
}
func (q *queueRouteQueue) EnqueueTranscription(ctx context.Context, job jobs.QueuedJob) error {
	return q.EnqueueJob(ctx, job)
}

func TestPartialInternalDispatchAndAdminRetryEachOwnOne503Event(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, mode := range []string{"partial", "retry"} {
		t.Run(mode, func(t *testing.T) {
			var logs bytes.Buffer
			prev := log.Logger
			log.Logger = zerolog.New(&logs).Level(zerolog.ErrorLevel)
			t.Cleanup(func() { log.Logger = prev })
			docID := uuid.New()
			first := jobs.QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: docID, JobType: "classification", State: "queued"}
			failed := jobs.QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: docID, JobType: "embedding", State: "queued"}
			store := &queueRouteStore{followups: []jobs.QueuedJob{first, failed}, retry: failed}
			queue := &queueRouteQueue{failAt: 2}
			if mode == "retry" {
				queue.failAt = 1
			}
			service := jobs.NewService(store, nil, queue)
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), Role: "admin"}}, time.Hour)
			router := NewRouter(nil, session, nil, nil, nil, NewAdminJobHandler(service), NewInternalJobHandler(service), "service-secret", nil)
			var request *http.Request
			if mode == "partial" {
				request = httptest.NewRequest(http.MethodPost, "/internal/v1/documents/"+docID.String()+"/processing-complete", strings.NewReader(`{"job_id":"`+uuid.NewString()+`","attempt_id":"`+uuid.NewString()+`"}`))
				request.Header.Set("Authorization", "Bearer service-secret")
			} else {
				request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/jobs/"+failed.JobID.String()+"/retry", nil)
				request.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			}
			request.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, request)
			if rec.Code != 503 || queue.calls != queue.failAt {
				t.Fatalf("durable dispatch %s: %d %s", mode, rec.Code, rec.Body.String())
			}
			var response map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			var body apiError
			if err := json.Unmarshal(response["error"], &body); err != nil || body.Code != "queue_unavailable" || body.RequestID != rec.Header().Get("X-Request-ID") {
				t.Fatalf("503 envelope: %s", rec.Body.String())
			}
			if mode == "partial" {
				var job jobs.QueuedJob
				if err := json.Unmarshal(response["job"], &job); err != nil || job.JobID != failed.JobID || job.AttemptID != failed.AttemptID {
					t.Fatalf("wrong durable followup: %s", rec.Body.String())
				}
			}
			if strings.Count(logs.String(), `"event":"request_outcome"`) != 1 || strings.Count(logs.String(), `"event":"operational_failure"`) != 1 || strings.Count(logs.String(), body.RequestID) != 2 {
				t.Fatalf("duplicate/unmatched events: %s", logs.String())
			}
			for _, part := range []string{docID.String(), failed.JobID.String(), failed.AttemptID.String(), `"retryable":true`, `"dispatch_state":"durable_pending"`, `"operation":"enqueue_job"`, `"cause_origin":"apps/server/internal/jobs/jobs.go:`} {
				if !strings.Contains(logs.String(), part) {
					t.Fatalf("missing %s: %s", part, logs.String())
				}
			}
			for _, secret := range []string{"private queue token", "payload", "service-secret", "test-session"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("leaked %q", secret)
				}
			}
		})
	}
}
