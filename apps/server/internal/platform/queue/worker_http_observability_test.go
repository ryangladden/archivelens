package queue

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestWorkerHTTPDispatchClassifiesStatusAndTimeoutWithoutLeaking(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name      string
			status    int
			retryable bool
			category  string
		}{
			{"invalid_worker_result", 422, false, "unknown"}, {"worker_outage", 503, true, "unknown"}, {"worker_timeout", 0, true, "timeout"},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var logs bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer private-service-credential" {
						t.Error("worker authorization missing")
					}
					if tc.status == 0 {
						// Bound the handler independently of cancellation: a client
						// timeout need not immediately close the server connection.
						select {
						case <-r.Context().Done():
						case <-time.After(150 * time.Millisecond):
						}
						return
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte("private worker response with signed URL"))
				}))
				defer worker.Close()
				dispatcher := &Dispatcher{workerURL: worker.URL, token: "private-service-credential", client: &http.Client{Timeout: 50 * time.Millisecond}}
				jobID, attemptID, documentID := uuid.New(), uuid.New(), uuid.New()
				task := asynq.NewTask(ArtifactJobType, []byte(`{"job_id":"`+jobID.String()+`","attempt_id":"`+attemptID.String()+`","document_id":"`+documentID.String()+`"}`))
				err := dispatcher.dispatchArtifacts(context.Background(), task)
				if err == nil || errors.Is(err, asynq.SkipRetry) == tc.retryable || !strings.Contains(diagnostics.Location(err), "platform/queue/dispatcher.go:") {
					t.Fatalf("lost worker HTTP cause: %v origin %s", err, diagnostics.Location(err))
				}
				var typed *WorkerHTTPError
				if !errors.As(err, &typed) || typed.Status != tc.status {
					t.Fatalf("missing bounded status: %v", err)
				}
				logDispatchError(context.Background(), task, err)
				event := logs.String()
				if strings.Count(event, `"event":"operational_failure"`) != 1 || !strings.Contains(event, `"operation":"dispatch_worker"`) || !strings.Contains(event, `"transport_category":"`+tc.category+`"`) || !strings.Contains(event, `"retryable":`+func() string {
					if tc.retryable {
						return "true"
					}
					return "false"
				}()) {
					t.Fatalf("worker failure event: %s", event)
				}
				if tc.status != 0 && !strings.Contains(event, `"worker_http_status":`+func() string {
					if tc.status == 422 {
						return "422"
					}
					return "503"
				}()) {
					t.Fatalf("missing HTTP status: %s", event)
				}
				for _, id := range []uuid.UUID{jobID, attemptID, documentID} {
					if !strings.Contains(event, id.String()) {
						t.Fatalf("missing id %s: %s", id, event)
					}
				}
				for _, secret := range []string{"private-service-credential", "private worker response", "signed URL", "Bearer", "http://", "private payload"} {
					if strings.Contains(event, secret) {
						t.Fatalf("leaked %q", secret)
					}
				}
			})
		}
	}
}
