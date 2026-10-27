package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestRequestIDUsesValidHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.GET("/failure", func(c *gin.Context) {
		if diagnostics.RequestID(c.Request.Context()) != requestID(c) {
			t.Errorf("request ID was not propagated to the service context")
		}
		writeError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed.")
	})

	expected := uuid.New()
	request := httptest.NewRequest(http.MethodGet, "/failure", nil)
	request.Header.Set("X-Request-ID", expected.String())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Header().Get("X-Request-ID") != expected.String() {
		t.Fatalf("response request ID = %q, want %q", response.Header().Get("X-Request-ID"), expected)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if body.Error.RequestID != expected.String() {
		t.Fatalf("body request ID = %q, want %q", body.Error.RequestID, expected)
	}
}

func TestRequestIDReplacesInvalidHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.GET("/failure", func(c *gin.Context) {
		writeValidationError(c, map[string]string{"body": "invalid"})
	})

	request := httptest.NewRequest(http.MethodGet, "/failure", nil)
	request.Header.Set("X-Request-ID", "not-a-request-id")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	requestID := response.Header().Get("X-Request-ID")
	if _, err := uuid.Parse(requestID); err != nil {
		t.Fatalf("response request ID = %q, want UUID: %v", requestID, err)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if body.Error.RequestID != requestID {
		t.Fatalf("body request ID = %q, want %q", body.Error.RequestID, requestID)
	}
}

func TestInternalErrorLogsTypeWithoutExposingCause(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	router := gin.New()
	router.Use(RequestID())
	serviceFailure := diagnostics.At(errors.New("database secret details"))
	router.GET("/failure", func(c *gin.Context) {
		writeInternalError(c, fmt.Errorf("load identity: %w", serviceFailure), "The request could not be completed.")
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/failure", nil))

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
	if strings.Contains(response.Body.String(), "database secret details") {
		t.Fatalf("internal error cause leaked in response: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "The request could not be completed.") {
		t.Fatalf("safe internal error message missing: %s", response.Body.String())
	}
	if strings.Contains(logs.String(), "database secret details") {
		t.Fatalf("internal error cause leaked in logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) || !strings.Contains(logs.String(), `"cause_type":"*errors.errorString"`) {
		t.Fatalf("safe outer and underlying error types missing from logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"cause_origin":"apps/server/internal/httpapi/errors_test.go:`) {
		t.Fatalf("service error origin missing from logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), response.Header().Get("X-Request-ID")) {
		t.Fatalf("request ID missing from logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"code_trace":[`) || !strings.Contains(logs.String(), "errors_test.go") {
		t.Fatalf("code location missing from logs: %s", logs.String())
	}
}

func TestInternalJobLookupDistinguishesMissingFromDatabaseFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	router := gin.New()
	router.Use(RequestID())
	router.GET("/missing", func(c *gin.Context) { (&InternalJobHandler{}).writeJobError(c, jobs.ErrNotFound) })
	router.GET("/database", func(c *gin.Context) {
		(&InternalJobHandler{}).writeJobError(c, diagnostics.At(errors.New("private database detail")))
	})
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{"/missing", http.StatusNotFound, "not_found"},
		{"/database", http.StatusInternalServerError, "internal_error"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))
		var body errorBody
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != tc.status || body.Error.Code != tc.code || body.Error.RequestID != response.Header().Get("X-Request-ID") {
			t.Fatalf("%s: status=%d body=%+v", tc.path, response.Code, body)
		}
		if strings.Contains(response.Body.String(), "private database detail") {
			t.Fatal("database detail leaked in response")
		}
	}
	if !strings.Contains(logs.String(), `"cause_origin":"apps/server/internal/httpapi/errors_test.go:`) || strings.Contains(logs.String(), "private database detail") {
		t.Fatalf("database failure log must contain safe origin only: %s", logs.String())
	}
}

func TestInternalJobDatabaseFailureLogsSafeIdentifiersAndSQLPosition(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	documentID, jobID, attemptID := uuid.New(), uuid.New(), uuid.New()
	router := gin.New()
	router.Use(RequestID())
	router.POST("/internal/v1/documents/:document_id/transcription", func(c *gin.Context) {
		cause := diagnostics.At(&pgconn.PgError{
			Code: "42P08", Position: 184, Message: "private document content",
		})
		(&InternalJobHandler{}).writeJobError(c, cause, errorLogIDs{
			DocumentID: documentID, JobID: jobID, AttemptID: attemptID,
		})
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost,
		"/internal/v1/documents/"+documentID.String()+"/transcription", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "internal_error" || body.Error.RequestID != response.Header().Get("X-Request-ID") {
		t.Fatalf("unsafe or untraceable response: %+v", body)
	}
	for _, expected := range []string{
		`"document_id":"` + documentID.String() + `"`,
		`"job_id":"` + jobID.String() + `"`,
		`"attempt_id":"` + attemptID.String() + `"`,
		`"sql_state":"42P08"`,
		`"sql_position":184`,
		body.Error.RequestID,
		`"cause_origin":"apps/server/internal/httpapi/errors_test.go:`,
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("missing safe diagnostic %q: %s", expected, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private document content") || strings.Contains(response.Body.String(), "private document content") {
		t.Fatalf("database message leaked: log=%s response=%s", logs.String(), response.Body.String())
	}
}

func TestSafeRecoveryReportsRequestAndCodeLocationWithoutSecrets(t *testing.T) {
	gin.SetMode(gin.DebugMode)
	t.Cleanup(func() { gin.SetMode(gin.TestMode) })
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	router := gin.New()
	router.Use(RequestID(), safeRecovery())
	router.GET("/panic/:id", func(c *gin.Context) { panic("private panic detail") })
	request := httptest.NewRequest(http.MethodGet, "/panic/private-path-secret?private=query-secret", nil)
	request.Header.Set("Cookie", "session=private-cookie")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", response.Code)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.RequestID == "" || body.Error.RequestID != response.Header().Get("X-Request-ID") {
		t.Fatalf("request ID missing: %+v", body)
	}
	if !strings.Contains(logs.String(), body.Error.RequestID) || !strings.Contains(logs.String(), "errors_test.go") || !strings.Contains(logs.String(), `"panic_type":"string"`) {
		t.Fatalf("safe panic trace missing: %s", logs.String())
	}
	for _, secret := range []string{"private panic detail", "private-cookie", "private-path-secret", "query-secret"} {
		if strings.Contains(logs.String(), secret) || strings.Contains(response.Body.String(), secret) {
			t.Fatalf("secret %q leaked", secret)
		}
	}
}

func TestCauseTypeSelectsOperationalCauseFromMultiWrap(t *testing.T) {
	queueFailure := fmt.Errorf("%w: retry job: %w", errors.New("queue unavailable"), &json.SyntaxError{})
	if got := diagnostics.CauseType(queueFailure); got != "*json.SyntaxError" {
		t.Fatalf("root error type = %q, want *json.SyntaxError", got)
	}
}

func TestQueueUnavailableErrorIncludesRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	router := gin.New()
	router.Use(RequestID())
	jobID := uuid.New()
	attemptID := uuid.New()
	queueFailure := diagnostics.At(errors.New("redis secret details"))
	router.GET("/failure", func(c *gin.Context) {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"job":   gin.H{"id": jobID.String()},
			"error": queueUnavailableError(c, queueFailure, "The job is durable.", jobID, attemptID),
		})
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/failure", nil))

	var body struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode queue-unavailable response: %v", err)
	}
	if response.Code != http.StatusServiceUnavailable || body.Job.ID != jobID.String() || body.Error.Code != "queue_unavailable" {
		t.Fatalf("queue-unavailable response changed: status=%d body=%+v", response.Code, body)
	}
	if body.Error.RequestID == "" || body.Error.RequestID != response.Header().Get("X-Request-ID") {
		t.Fatalf("response request ID = %q, want %q", body.Error.RequestID, response.Header().Get("X-Request-ID"))
	}
	if !strings.Contains(logs.String(), body.Error.RequestID) || !strings.Contains(logs.String(), `"code":"queue_unavailable"`) {
		t.Fatalf("queue-unavailable response has no matching log: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"job_id":"`+jobID.String()+`"`) || !strings.Contains(logs.String(), `"attempt_id":"`+attemptID.String()+`"`) {
		t.Fatalf("queue-unavailable log does not identify the durable attempt: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"cause_origin":"apps/server/internal/httpapi/errors_test.go:`) || strings.Contains(logs.String(), "redis secret details") {
		t.Fatalf("queue-unavailable log must include a safe origin: %s", logs.String())
	}
}

func TestAdminBulkRetryQueueFailureReportsPartialProgress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	jobID, attemptID := uuid.New(), uuid.New()
	router := gin.New()
	router.Use(RequestID())
	router.POST("/admin/retry", func(c *gin.Context) {
		(&AdminJobHandler{}).writeError(c, &jobs.QueueDispatchError{
			JobID: jobID, AttemptID: attemptID, Retried: 3,
			Err: fmt.Errorf("%w: %w", jobs.ErrQueueUnavailable, diagnostics.At(errors.New("redis secret details"))),
		})
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/admin/retry", nil))
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode retry error: %v", err)
	}
	if response.Code != http.StatusServiceUnavailable || body.Error.Code != "queue_unavailable" || body.Error.RequestID != response.Header().Get("X-Request-ID") || body.Error.Retried != 3 {
		t.Fatalf("retry response lost partial progress: status=%d body=%+v", response.Code, body)
	}
	if !strings.Contains(body.Error.Message, "3 durable retries") {
		t.Fatalf("bulk retry message does not clarify partial progress: %q", body.Error.Message)
	}
	if !strings.Contains(logs.String(), `"job_id":"`+jobID.String()+`"`) || !strings.Contains(logs.String(), `"attempt_id":"`+attemptID.String()+`"`) || !strings.Contains(logs.String(), body.Error.RequestID) {
		t.Fatalf("retry log does not identify request and durable attempt: %s", logs.String())
	}
	if strings.Contains(logs.String(), "redis secret details") || strings.Contains(response.Body.String(), "redis secret details") {
		t.Fatalf("queue failure details leaked: log=%s response=%s", logs.String(), response.Body.String())
	}
	if !strings.Contains(logs.String(), `"cause_origin":"apps/server/internal/httpapi/errors_test.go:`) {
		t.Fatalf("retry log lacks the queue error location: %s", logs.String())
	}
}

func TestInternalRetryQueueFailureReturns503AndLogsAttempt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })
	jobID, attemptID := uuid.New(), uuid.New()
	router := gin.New()
	router.Use(RequestID())
	router.POST("/internal/retry", func(c *gin.Context) {
		(&InternalJobHandler{}).writeJobError(c, &jobs.QueueDispatchError{
			JobID: jobID, AttemptID: attemptID,
			Err: fmt.Errorf("%w: %w", jobs.ErrQueueUnavailable, diagnostics.At(errors.New("private queue detail"))),
		})
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/internal/retry", nil))
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusServiceUnavailable || body.Error.Code != "queue_unavailable" || body.Error.RequestID != response.Header().Get("X-Request-ID") {
		t.Fatalf("status=%d body=%+v", response.Code, body)
	}
	if !strings.Contains(body.Error.Message, "recorded") || !strings.Contains(logs.String(), jobID.String()) || !strings.Contains(logs.String(), attemptID.String()) || !strings.Contains(logs.String(), body.Error.RequestID) {
		t.Fatalf("saved retry identity missing: body=%+v logs=%s", body, logs.String())
	}
	if strings.Contains(response.Body.String(), "private queue detail") || strings.Contains(logs.String(), "private queue detail") {
		t.Fatal("queue detail leaked")
	}
}
