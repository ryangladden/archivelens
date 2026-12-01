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
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	platformqueue "github.com/ryangladden/archivelens/apps/server/internal/platform/queue"
)

type durableUploadStore struct {
	reportStore
	job documents.Job
}

func (s *durableUploadStore) ArtifactJob(context.Context, uuid.UUID) (documents.Job, error) {
	return s.job, nil
}

type failingArtifactQueue struct {
	calls int
	last  platformqueue.ArtifactJob
}

func (q *failingArtifactQueue) EnqueueArtifact(_ context.Context, job platformqueue.ArtifactJob) error {
	q.calls++
	q.last = job
	return errors.New("private redis password and queue payload")
}

func TestInitialDurableEnqueueFailureHasOneCorrelatedEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prev := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prev })
			docID, jobID, attemptID := uuid.New(), uuid.New(), uuid.New()
			store := &durableUploadStore{reportStore: reportStore{doc: documents.Document{ID: docID, UploadState: "uploaded", ArtifactProcessingState: "queued"}, allowed: true}, job: documents.Job{ID: jobID, DocumentID: docID, State: "queued", CurrentAttemptID: attemptID}}
			queue := &failingArtifactQueue{}
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), Role: "user"}}, time.Hour)
			router := NewRouter(nil, session, nil, NewDocumentHandler(documents.NewService(store, nil, queue, 1<<20), nil, nil), nil, nil, &InternalJobHandler{}, "service-secret", nil)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID.String()+"/upload-complete?token=private", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			var response struct {
				Job   documents.Job `json:"job"`
				Error apiError      `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != 503 || response.Error.Code != "queue_unavailable" || response.Error.RequestID != rec.Header().Get("X-Request-ID") || response.Job.ID != jobID || response.Job.CurrentAttemptID != attemptID || queue.calls != 1 || queue.last.DocumentID != docID || store.job.State != "queued" {
				t.Fatalf("durable 503 not preserved: %d %s", rec.Code, rec.Body.String())
			}
			if strings.Count(logs.String(), `"event":"operational_failure"`) != 1 || strings.Count(logs.String(), `"event":"request_outcome"`) != 1 || strings.Count(logs.String(), response.Error.RequestID) != 2 {
				t.Fatalf("duplicate or uncorrelated failure: %s", logs.String())
			}
			for _, part := range []string{docID.String(), jobID.String(), attemptID.String(), `"operation":"enqueue_job"`, `"dispatch_state":"durable_pending"`, `"retryable":true`, `"cause_origin":"apps/server/internal/documents/documents.go:`} {
				if !strings.Contains(logs.String(), part) {
					t.Fatalf("missing %s: %s", part, logs.String())
				}
			}
			for _, secret := range []string{"private redis password", "queue payload", "token=private", "test-session", "service-secret"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("leaked %q", secret)
				}
			}
		})
	}
}
