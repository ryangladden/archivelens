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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type workerCallbackStore struct {
	jobs.Store
	stateErr, heartbeatErr, recordErr       error
	stateCalls, heartbeatCalls, recordCalls int
	durableState                            string
}

func (s *workerCallbackStore) UpdateState(context.Context, uuid.UUID, jobs.StateUpdate) error {
	s.stateCalls++
	if s.stateErr != nil {
		return s.stateErr
	}
	s.durableState = "accepted"
	return nil
}
func (s *workerCallbackStore) Heartbeat(context.Context, uuid.UUID, uuid.UUID) error {
	s.heartbeatCalls++
	return s.heartbeatErr
}

func (s *workerCallbackStore) RecordTranscription(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, jobs.TranscriptionInput) error {
	s.recordCalls++
	if s.recordErr != nil {
		return s.recordErr
	}
	s.durableState = "transcription_recorded"
	return nil
}

func TestInternalCallbacksClassifyStaleAndUnexpectedWithoutLeakingWorkerInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			store := &workerCallbackStore{}
			router := NewRouter(nil, nil, nil, nil, nil, nil, NewInternalJobHandler(jobs.NewService(store, nil, nil)), "private-service-token", nil)
			jobID, attemptID, requestID := uuid.New(), uuid.New(), uuid.New()
			call := func(path, body, token string) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, path+"?secret-query=value", strings.NewReader(body))
				if strings.HasSuffix(path, "/jobs/"+jobID.String()) {
					req.Method = http.MethodPatch
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("X-Request-ID", requestID.String())
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}
			heartbeat := "/internal/v1/jobs/" + jobID.String() + "/heartbeat"
			state := "/internal/v1/jobs/" + jobID.String()
			hbBody := `{"attempt_id":"` + attemptID.String() + `","private_payload":"secret text"}`
			// Never parse a worker body without an authenticated internal token.
			for _, token := range []string{"", "wrong-service-token"} {
				logs.Reset()
				rec := call(heartbeat, hbBody, token)
				var denied errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &denied); err != nil || rec.Code != 401 || denied.Error.RequestID != requestID.String() || store.heartbeatCalls != 0 || strings.Count(logs.String(), `"event":"operational_failure"`) != 0 || strings.Count(logs.String(), `"event":"request_outcome"`) != 1 {
					t.Fatalf("internal auth bypass or missing outcome: %d %s", rec.Code, logs.String())
				}
			}
			cases := []struct {
				path, body, operation string
				failure               error
				status                int
			}{
				{state, `{"attempt_id":"` + attemptID.String() + `","state":"accepted","worker_id":"secret-worker-payload"}`, "update_job_state", errors.New("private DB connection and credential"), 500},
				{heartbeat, `{"attempt_id":"` + attemptID.String() + `"}`, "heartbeat_job", context.DeadlineExceeded, 500},
				{heartbeat, `{"attempt_id":"` + attemptID.String() + `"}`, "heartbeat_job", jobs.ErrStaleAttempt, 409},
			}
			for _, tc := range cases {
				logs.Reset()
				store.stateErr, store.heartbeatErr = nil, nil
				if tc.operation == "update_job_state" {
					store.stateErr = tc.failure
				} else {
					store.heartbeatErr = tc.failure
				}
				rec := call(tc.path, tc.body, "private-service-token")
				var response errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != tc.status || response.Error.RequestID != requestID.String() || rec.Header().Get("X-Request-ID") != requestID.String() {
					t.Fatalf("callback classification: %d %s", rec.Code, rec.Body.String())
				}
				wantCode := "internal_error"
				if tc.status == 409 {
					wantCode = "stale_attempt"
				}
				if response.Error.Code != wantCode || store.durableState != "" {
					t.Fatalf("callback changed durable state: %d %s", rec.Code, rec.Body.String())
				}
				expected := 0
				if tc.status >= 500 {
					expected = 1
				}
				if strings.Count(logs.String(), `"event":"operational_failure"`) != expected || strings.Count(logs.String(), `"event":"request_outcome"`) != 1 {
					t.Fatalf("duplicate/missing failure: %s", logs.String())
				}
				if expected == 1 {
					for _, part := range []string{jobID.String(), attemptID.String(), `"operation":"` + tc.operation + `"`, `"cause_origin":"apps/server/internal/jobs/jobs.go:`} {
						if !strings.Contains(logs.String(), part) {
							t.Fatalf("missing %s: %s", part, logs.String())
						}
					}
					if tc.operation == "heartbeat_job" && !strings.Contains(logs.String(), `"cause_category":"deadline_exceeded"`) {
						t.Fatalf("timeout lost: %s", logs.String())
					}
				}
				for _, secret := range []string{"private DB connection", "secret-worker-payload", "secret-query", "private-service-token"} {
					if strings.Contains(logs.String(), secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("secret leak %q", secret)
					}
				}
			}
		})
	}
}
