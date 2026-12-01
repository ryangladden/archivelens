package httpapi

import (
	"bytes"
	"context"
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

func TestSemanticWorkerTimeoutConnectionAndRequestConstructionAreSafe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name, category string
			endpoint       func() string
			timeout        bool
		}{
			{"timeout", "timeout", func() string { return "" }, true},
			{"connection", "transport", func() string {
				server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
				url := server.URL
				server.Close()
				return url
			}, false},
			{"construction", "transport", func() string { return "http://[bad" }, false},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var output bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				workerURL := tc.endpoint()
				if tc.timeout {
					server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { time.Sleep(60 * time.Millisecond) }))
					defer server.Close()
					workerURL = server.URL
				}
				user := auth.User{ID: uuid.New(), Role: "user"}
				service := documents.NewService(&exactSearchStore{}, nil, nil, 0)
				service.SetQueryEmbedder(documents.NewWorkerQueryEmbedder(workerURL, "private-token"))
				router := NewRouter(nil, auth.NewService(discoveryAuthStore{user: user}, time.Hour), nil, NewDocumentHandler(service, nil, nil), nil, nil, &InternalJobHandler{}, "private-internal-token", nil)
				req := httptest.NewRequest(http.MethodPost, "/api/v1/search?private-path=1", strings.NewReader(`{"mode":"semantic","query":"private document text"}`))
				req.Header.Set("Content-Type", "application/json")
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				if tc.timeout {
					ctx, cancel := context.WithTimeout(req.Context(), 15*time.Millisecond)
					defer cancel()
					req = req.WithContext(ctx)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				entry := output.String()
				if rec.Code != 503 || strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || !strings.Contains(entry, `"worker_category":"`+tc.category+`"`) || !strings.Contains(entry, `"operation":"embed_query"`) || !strings.Contains(entry, rec.Header().Get("X-Request-ID")) {
					t.Fatalf("transport classification changed: %d %s", rec.Code, entry)
				}
				for _, secret := range []string{"private document text", "private-token", "private-internal-token", "private-path", "http://[bad"} {
					if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("secret in event/response: %s", secret)
					}
				}
			})
		}
	}
}
