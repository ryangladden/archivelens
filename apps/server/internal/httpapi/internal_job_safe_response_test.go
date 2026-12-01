package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestInternalWorkerResultRejectionIsSafeAndCorrelatedAtEveryLevel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, sentinel := range []error{jobs.ErrInvalidArtifact, jobs.ErrInvalidState} {
			t.Run(level.String()+"/"+sentinel.Error(), func(t *testing.T) {
				var logs bytes.Buffer
				prev := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prev })
				doc, job, attempt := uuid.New(), uuid.New(), uuid.New()
				router := gin.New()
				router.Use(RequestID(), RequestOutcome())
				router.POST("/internal/v1/documents/:document_id/transcription", func(c *gin.Context) {
					cause := diagnostics.At(fmt.Errorf("%w: private document content, signed URL and bearer token", sentinel))
					(&InternalJobHandler{}).writeJobError(c, cause, errorLogIDs{DocumentID: doc, JobID: job, AttemptID: attempt})
				})
				req := httptest.NewRequest(http.MethodPost, "/internal/v1/documents/"+doc.String()+"/transcription?private=secret", nil)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				var body errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 422 || body.Error.Code != "invalid_worker_result" || body.Error.RequestID != rec.Header().Get("X-Request-ID") || body.Error.Message != "The worker result is invalid for the current job or attempt." {
					t.Fatalf("unsafe worker error %d %s", rec.Code, rec.Body.String())
				}
				if strings.Count(logs.String(), `"event":"worker_result_rejected"`) != 1 || strings.Count(logs.String(), `"event":"request_outcome"`) != 1 || strings.Count(logs.String(), body.Error.RequestID) != 2 {
					t.Fatalf("unmatched diagnostic: %s", logs.String())
				}
				for _, part := range []string{doc.String(), job.String(), attempt.String(), `"cause_origin":"apps/server/internal/httpapi/internal_job_safe_response_test.go:`} {
					if !strings.Contains(logs.String(), part) {
						t.Fatalf("missing %s: %s", part, logs.String())
					}
				}
				for _, secret := range []string{"private document content", "signed URL", "bearer token", "private=secret"} {
					if strings.Contains(logs.String(), secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("leaked %q", secret)
					}
				}
			})
		}
	}
}
