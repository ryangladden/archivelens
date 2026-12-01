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

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

func artifactHTTPError(status int, code string) error {
	return &platformstorage.OperationError{Operation: "head_object", Err: &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}},
		Err:      &smithy.GenericAPIError{Code: code, Message: "secret URL body"},
	}}
}

func TestArtifactCheckCallbackOwnsOneBoundedEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name    string
			cause   error
			missing bool
			status  int
			code    string
		}{
			{"missing", artifactHTTPError(404, "NoSuchKey"), true, 422, "invalid_worker_result"},
			{"ambiguous404", artifactHTTPError(404, "private-code"), false, 503, "storage_unavailable"},
			{"denied", artifactHTTPError(403, "AccessDenied"), false, 503, "storage_unavailable"},
			{"timeout", &platformstorage.OperationError{Operation: "head_object", Err: context.DeadlineExceeded}, false, 503, "storage_unavailable"},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var logs bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				doc, job, attempt, requestID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
				cause := diagnostics.At(tc.cause)
				failure := &jobs.RequiredArtifactCheckFailure{Kind: "thumbnail", Missing: tc.missing, Cause: cause}
				if !errors.Is(failure, tc.cause) || errors.Is(failure, jobs.ErrInvalidArtifact) != tc.missing {
					t.Fatal("cause or classification lost")
				}
				router := gin.New()
				router.Use(RequestID(), RequestOutcome())
				router.POST("/internal/v1/documents/:document_id/processing-complete", func(c *gin.Context) {
					(&InternalJobHandler{}).writeJobError(c, failure, errorLogIDs{DocumentID: doc, JobID: job, AttemptID: attempt})
				})
				req := httptest.NewRequest(http.MethodPost, "/internal/v1/documents/"+doc.String()+"/processing-complete?secret-query=1", nil)
				req.Header.Set("X-Request-ID", requestID.String())
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				var body errorBody
				if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != tc.status || body.Error.Code != tc.code || body.Error.RequestID != requestID.String() {
					t.Fatalf("unsafe callback: %d %s", rec.Code, rec.Body.String())
				}
				entry := logs.String()
				eventName := "operational_failure"
				if tc.missing {
					eventName = "worker_result_rejected"
				}
				for _, part := range []string{`"event":"` + eventName + `"`, `"operation":"check_required_artifact"`, `"artifact_kind":"thumbnail"`, `"storage_operation":"head_object"`, `"document_id":"` + doc.String() + `"`, `"job_id":"` + job.String() + `"`, `"attempt_id":"` + attempt.String() + `"`, `"request_id":"` + requestID.String() + `"`} {
					if !strings.Contains(entry, part) {
						t.Fatalf("missing %s: %s", part, entry)
					}
				}
				if tc.name != "timeout" && !strings.Contains(entry, `"s3_http_status":`) {
					t.Fatalf("lost S3 status: %s", entry)
				}
				if strings.Count(entry, `"event":"`+eventName+`"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Contains(entry, "secret URL") || strings.Contains(entry, "secret-query") || strings.Contains(entry, "private-code") {
					t.Fatalf("duplicate/unsafe event: %s", entry)
				}
			})
		}
	}
}
