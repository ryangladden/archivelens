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
)

func TestRequestIDUsesValidHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.GET("/failure", func(c *gin.Context) {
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
	router.GET("/failure", func(c *gin.Context) {
		writeInternalError(c, errors.New("database secret details"), "The request could not be completed.")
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
	if !strings.Contains(logs.String(), `"error_type":"*errors.errorString"`) {
		t.Fatalf("safe error type missing from logs: %s", logs.String())
	}
	if !strings.Contains(logs.String(), response.Header().Get("X-Request-ID")) {
		t.Fatalf("request ID missing from logs: %s", logs.String())
	}
}
