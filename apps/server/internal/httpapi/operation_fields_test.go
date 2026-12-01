package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

func TestStorageOperationLabelRejectsUnexpectedInput(t *testing.T) {
	if got := safeStorageOperation("private SQL text and URL"); got != "unknown" {
		t.Fatalf("unbounded storage operation: %s", got)
	}
}

func TestCallbackStorageOperationsAreDistinctAndMethodIsBounded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var output bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&output).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			router := gin.New()
			router.Use(RequestID(), RequestOutcome(), func(c *gin.Context) { c.Request.Method = "SECRET-METHOD"; c.Next() })
			jobID := uuid.New()
			router.Handle(http.MethodPost, "/internal/v1/jobs/:job_id/heartbeat", func(c *gin.Context) {
				(&InternalJobHandler{}).writeJobError(c, fmt.Errorf("private SQL detail: %w", &storage.OperationError{Operation: "head_object", Err: errors.New("secret dependency detail")}), errorLogIDs{JobID: jobID, AttemptID: uuid.New()})
			})
			req := httptest.NewRequest(http.MethodPost, "/internal/v1/jobs/"+jobID.String()+"/heartbeat?secret=value", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != 500 {
				t.Fatalf("status %d", rec.Code)
			}
			lines := strings.Split(strings.TrimSpace(output.String()), "\n")
			if len(lines) != 2 {
				t.Fatalf("events: %s", output.String())
			}
			for _, line := range lines {
				if strings.Count(line, `"operation":`) != 1 && strings.Contains(line, `"event":"operational_failure"`) {
					t.Fatalf("duplicate operation keys: %s", line)
				}
				if strings.Contains(line, "SECRET-METHOD") || strings.Contains(line, "private SQL") || strings.Contains(line, "secret dependency") || strings.Contains(line, "secret=value") {
					t.Fatalf("unsafe log: %s", line)
				}
			}
			if !strings.Contains(output.String(), `"operation":"heartbeat_job"`) || !strings.Contains(output.String(), `"storage_operation":"head_object"`) || strings.Count(output.String(), `"method":"OTHER"`) != 2 || !strings.Contains(output.String(), jobID.String()) {
				t.Fatalf("operation, method or job ID missing: %s", output.String())
			}
		})
	}
}
