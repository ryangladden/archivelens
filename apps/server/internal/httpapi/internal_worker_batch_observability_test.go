package httpapi

import (
	"bytes"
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

func TestInternalTranscriptionBatchClassifiesExpectedAndUnexpectedWithoutSaving(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			err             error
			status          int
			code, operation string
			oper, rejected  int
		}{
			{errors.New("secret database record failure with source text"), 500, "internal_error", "record_transcription", 1, 0},
			{jobs.ErrStaleAttempt, 409, "stale_attempt", "", 0, 0},
			{jobs.ErrInvalidArtifact, 422, "invalid_worker_result", "", 0, 1},
		} {
			t.Run(level.String()+"/"+tc.code, func(t *testing.T) {
				var logs bytes.Buffer
				previous := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = previous })
				store := &workerCallbackStore{recordErr: tc.err}
				router := NewRouter(nil, nil, nil, nil, nil, nil, NewInternalJobHandler(jobs.NewService(store, nil, nil)), "private-service-token", nil)
				docID, jobID, attemptID := uuid.New(), uuid.New(), uuid.New()
				body := `{"job_id":"` + jobID.String() + `","attempt_id":"` + attemptID.String() + `","method":"ocr","provider_type":"local","model":"test","model_version":"v1","configuration_version":"v1","total_spans":1,"spans":[{"ordinal":0,"span_type":"visual_line","original_transcription":"private document words","page_number":1}]}`
				req := httptest.NewRequest(http.MethodPost, "/internal/v1/documents/"+docID.String()+"/transcription?private-url=secret", strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer private-service-token")
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				var result errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != tc.status || result.Error.Code != tc.code || result.Error.RequestID != rec.Header().Get("X-Request-ID") || store.recordCalls != 1 || store.durableState != "" {
					t.Fatalf("callback changed durable state or classification: %d %s", rec.Code, rec.Body.String())
				}
				if strings.Count(logs.String(), `"event":"request_outcome"`) != 1 || strings.Count(logs.String(), `"event":"operational_failure"`) != tc.oper || strings.Count(logs.String(), `"event":"worker_result_rejected"`) != tc.rejected {
					t.Fatalf("duplicate/missing events: %s", logs.String())
				}
				if tc.oper == 1 {
					for _, part := range []string{docID.String(), jobID.String(), attemptID.String(), `"operation":"record_transcription"`, `"cause_origin":"apps/server/internal/jobs/jobs.go:`} {
						if !strings.Contains(logs.String(), part) {
							t.Fatalf("missing %s: %s", part, logs.String())
						}
					}
				}
				for _, secret := range []string{"private document words", "secret database record failure", "private-url", "private-service-token"} {
					if strings.Contains(logs.String(), secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("leaked %q", secret)
					}
				}
			})
		}
	}
}
