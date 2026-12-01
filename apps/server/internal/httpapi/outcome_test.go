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

func TestRequestOutcomeCorrelationAtEveryLevel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.WarnLevel, zerolog.InfoLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Logger
			log.Logger = zerolog.New(&output).Level(level)
			t.Cleanup(func() { log.Logger = previous })
			router := gin.New()
			router.Use(RequestID(), RequestOutcome(), safeRecovery())
			router.GET("/api/v1/validate", func(c *gin.Context) { writeValidationError(c, map[string]string{"body": "invalid"}) })
			router.GET("/api/v1/unauthorized", Authentication(nil), func(c *gin.Context) { c.Status(204) })
			router.GET("/api/v1/forbidden", func(c *gin.Context) { writeError(c, 403, "forbidden", "Access is denied."); c.Abort() })
			router.GET("/api/v1/resources/:id", func(c *gin.Context) { writeError(c, 404, "not_found", "Resource not found.") })
			internal := router.Group("/internal/v1", InternalAuthentication("test-service-token"))
			internal.GET("/auth", func(c *gin.Context) { c.Status(204) })
			router.GET("/internal/v1/failure", func(c *gin.Context) { writeInternalError(c, errors.New("secret dependency token"), "Request failed.") })
			router.GET("/internal/v1/queue", func(c *gin.Context) {
				c.JSON(503, gin.H{"error": queueUnavailableError(c, errors.New("secret queue credential"), "Queued.", uuid.New(), uuid.New())})
			})
			router.GET("/api/v1/direct", func(c *gin.Context) { c.JSON(503, gin.H{"error": "unavailable"}) })
			router.GET("/api/v1/limit", func(c *gin.Context) {
				setOutcomeCode(c, "discovery_query_limit")
				c.JSON(422, gin.H{"error": apiError{Code: "discovery_query_limit", RequestID: requestID(c)}})
			})
			router.GET("/api/v1/panic", func(c *gin.Context) { panic("secret panic text") })
			router.GET("/api/v1/ok", func(c *gin.Context) { c.Status(204) })
			cases := []struct {
				path        string
				status      int
				code, route string
				bodyID      bool
			}{
				{"/api/v1/validate", 400, "validation_failed", "/api/v1/validate", true},
				{"/api/v1/unauthorized", 401, "unauthorized", "/api/v1/unauthorized", true},
				{"/api/v1/forbidden", 403, "forbidden", "/api/v1/forbidden", true},
				{"/api/v1/resources/secret-resource", 404, "not_found", "/api/v1/resources/:id", true},
				{"/api/v1/unmatched-secret", 404, "not_found", "unmatched", false},
				{"/internal/v1/auth", 401, "unauthorized", "/internal/v1/auth", true},
				{"/internal/v1/failure", 500, "internal_error", "/internal/v1/failure", true},
				{"/internal/v1/queue", 503, "queue_unavailable", "/internal/v1/queue", true},
				{"/api/v1/direct", 503, "service_unavailable", "/api/v1/direct", false},
				{"/api/v1/limit", 422, "discovery_query_limit", "/api/v1/limit", true},
				{"/api/v1/panic", 500, "internal_error", "/api/v1/panic", true},
				{"/api/v1/ok", 204, "ok", "/api/v1/ok", false},
			}
			for index, tc := range cases {
				output.Reset()
				req := httptest.NewRequest(http.MethodGet, tc.path+"?token=secret-query", strings.NewReader(`{"filename":"secret-filename.pdf","url":"https://storage.invalid/secret-presign"}`))
				if index == 0 {
					req.Header.Set("X-Request-ID", "00000000-0000-4000-8000-000000000001")
				} else {
					req.Header.Set("X-Request-ID", "invalid-secret-request-id")
				}
				req.Header.Set("Cookie", "session=secret-cookie")
				req.Header.Set("Authorization", "Bearer secret-token")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != tc.status {
					t.Fatalf("%s status %d", tc.path, rec.Code)
				}
				id := rec.Header().Get("X-Request-ID")
				if _, err := uuid.Parse(id); err != nil {
					t.Fatalf("%s invalid ID %q", tc.path, id)
				}
				if index == 0 && id != "00000000-0000-4000-8000-000000000001" {
					t.Fatalf("valid client request ID was not preserved: %q", id)
				}
				if tc.bodyID {
					var body struct {
						Error apiError `json:"error"`
					}
					if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.RequestID != id {
						t.Fatalf("%s body ID mismatch: %s", tc.path, rec.Body.String())
					}
				}
				var outcomes []map[string]any
				var operational []map[string]any
				for _, line := range bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n")) {
					if len(line) == 0 {
						continue
					}
					var event map[string]any
					if err := json.Unmarshal(line, &event); err != nil {
						t.Fatalf("invalid log: %s", line)
					}
					if event["event"] == "request_outcome" {
						outcomes = append(outcomes, event)
					}
					if event["event"] == "operational_failure" {
						operational = append(operational, event)
					}
				}
				if len(outcomes) != 1 {
					if tc.status < 400 && level > zerolog.InfoLevel && len(outcomes) == 0 {
						continue
					}
					t.Fatalf("%s expected one outcome at %s: %s", tc.path, level, output.String())
				}
				event := outcomes[0]
				if (tc.path == "/internal/v1/failure" || tc.path == "/internal/v1/queue" || tc.path == "/api/v1/panic") &&
					(len(operational) != 1 || operational[0]["request_id"] != id) {
					t.Fatalf("%s expected one correlated operational event: %s", tc.path, output.String())
				}
				if event["request_id"] != id || event["method"] != "GET" || event["route"] != tc.route || event["code"] != tc.code || event["status"] != float64(tc.status) || event["duration_ms"] == nil {
					t.Fatalf("%s invalid outcome: %v", tc.path, event)
				}
				for _, secret := range []string{"secret-query", "secret-resource", "secret dependency token", "secret queue credential", "secret panic text", "secret-cookie", "secret-token", "invalid-secret-request-id", "secret-filename.pdf", "secret-presign"} {
					if strings.Contains(output.String(), secret) {
						t.Fatalf("%s leaked %q: %s", tc.path, secret, output.String())
					}
				}
			}
		})
	}
}
