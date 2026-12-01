package httpapi

import (
	"bytes"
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
)

func TestRealRouterOutcomesAtDiagnosticLevels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.WarnLevel, zerolog.InfoLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var output bytes.Buffer
			prev := log.Logger
			log.Logger = zerolog.New(&output).Level(level)
			t.Cleanup(func() { log.Logger = prev })
			docID := uuid.New()
			store := &reportStore{doc: documents.Document{ID: docID, UploadState: "pending"}, allowed: true}
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), Role: "user"}}, time.Hour)
			router := NewRouter(nil, session, nil, NewDocumentHandler(documents.NewService(store, reportStorage{}, nil, 0), nil, nil), nil, nil, &InternalJobHandler{}, "service-secret", nil)
			for _, tc := range []struct {
				method, path, body, cookie, auth string
				status                           int
				route                            string
			}{
				{"GET", "/health/live", "", "", "", 200, "/health/live"},
				{"GET", "/api/v1/documents/" + docID.String(), "", "", "", 401, "/api/v1/documents/:document_id"},
				{"POST", "/api/v1/documents/not-a-uuid/upload", "", "test-session", "", 400, "/api/v1/documents/:document_id/upload"},
				{"POST", "/api/v1/documents/" + docID.String() + "/upload-failure-report", `{"upload_attempt_id":"` + uuid.NewString() + `","phase":"put","category":"http_rejected","page_number":1,"http_status":403}`, "test-session", "", 404, "/api/v1/documents/:document_id/upload-failure-report"},
				{"POST", "/internal/v1/ollama-admission/acquire", `{"owner":"` + uuid.NewString() + `"}`, "", "Bearer service-secret", 503, "/internal/v1/ollama-admission/:action"},
				{"GET", "/api/v1/persons", "", "test-session", "", 500, "/api/v1/persons"},
			} {
				output.Reset()
				request := httptest.NewRequest(tc.method, tc.path+"?secret-query=value", strings.NewReader(tc.body))
				request.Header.Set("Content-Type", "application/json")
				if tc.cookie != "" {
					request.AddCookie(&http.Cookie{Name: sessionCookie, Value: tc.cookie})
				}
				if tc.auth != "" {
					request.Header.Set("Authorization", tc.auth)
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				if response.Code != tc.status {
					t.Fatalf("%s: %d body=%s", tc.path, response.Code, response.Body.String())
				}
				id := response.Header().Get("X-Request-ID")
				if _, err := uuid.Parse(id); err != nil {
					t.Fatal("missing request ID")
				}
				var outcomes []map[string]any
				for _, line := range bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n")) {
					if len(line) == 0 {
						continue
					}
					var event map[string]any
					if err := json.Unmarshal(line, &event); err != nil {
						t.Fatalf("invalid event: %s", line)
					}
					if event["event"] == "request_outcome" {
						outcomes = append(outcomes, event)
					}
				}
				if tc.status == 200 {
					if len(outcomes) != 0 {
						t.Fatalf("health success should be suppressed: %s", output.String())
					}
					continue
				}
				if len(outcomes) != 1 || outcomes[0]["request_id"] != id || outcomes[0]["route"] != tc.route || outcomes[0]["status"] != float64(tc.status) {
					t.Fatalf("bad outcome: %s", output.String())
				}
				wantLevel := "warn"
				if tc.status >= 500 {
					wantLevel = "error"
				}
				if outcomes[0]["level"] != wantLevel {
					t.Fatalf("severity %v want %s", outcomes[0]["level"], wantLevel)
				}
				for _, secret := range []string{"secret-query", "service-secret", "test-session", "secret database detail"} {
					if strings.Contains(output.String(), secret) {
						t.Fatalf("leaked %q", secret)
					}
				}
			}
			store.getErr = errors.New("secret database detail")
			output.Reset()
			request := httptest.NewRequest("GET", "/api/v1/documents/"+docID.String(), nil)
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != 500 || strings.Count(output.String(), `"event":"request_outcome"`) != 1 || strings.Count(output.String(), `"event":"operational_failure"`) != 1 || strings.Contains(output.String(), "secret database detail") {
				t.Fatalf("real operational response: %d %s", response.Code, output.String())
			}
		})
	}
}
