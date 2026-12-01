package httpapi

import (
	"bytes"
	"encoding/json"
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

func TestSemanticWorkerResponseClassificationAndAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			status   int
			category string
		}{{422, "rejected"}, {401, "unauthorized"}, {503, "unavailable"}} {
			t.Run(level.String()+"/"+tc.category, func(t *testing.T) {
				var output bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				calls := 0
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					if r.Header.Get("Authorization") != "Bearer private-worker-token" {
						t.Error("worker not authenticated")
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte("secret worker response"))
				}))
				defer upstream.Close()
				user := auth.User{ID: uuid.New(), Role: "user"}
				service := documents.NewService(&exactSearchStore{}, nil, nil, 0)
				service.SetQueryEmbedder(documents.NewWorkerQueryEmbedder(upstream.URL, "private-worker-token"))
				session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
				router := NewRouter(nil, session, nil, NewDocumentHandler(service, nil, nil), nil, nil, &InternalJobHandler{}, "private-internal-token", nil)
				requestID := uuid.New()
				request := func(cookie bool) *httptest.ResponseRecorder {
					req := httptest.NewRequest(http.MethodPost, "/api/v1/search?secret-path=1", strings.NewReader(`{"mode":"semantic","query":"secret search content","page":1}`))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("X-Request-ID", requestID.String())
					if cookie {
						req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
					}
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)
					return rec
				}
				denied := request(false)
				if denied.Code != 401 || calls != 0 || strings.Contains(output.String(), `"event":"operational_failure"`) {
					t.Fatalf("unauthenticated search reached worker: %d %s", denied.Code, output.String())
				}
				output.Reset()
				rec := request(true)
				var body errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 503 || body.Error.Code != "semantic_search_unavailable" || body.Error.RequestID != rec.Header().Get("X-Request-ID") || calls != 1 {
					t.Fatalf("semantic search classification changed: %d %s", rec.Code, rec.Body.String())
				}
				entry := output.String()
				for _, part := range []string{`"operation":"embed_query"`, `"worker_category":"` + tc.category + `"`, `"worker_http_status":`, `"request_id":"` + requestID.String() + `"`, `"cause_origin":"apps/server/internal/documents/query_embedder.go:`} {
					if !strings.Contains(entry, part) {
						t.Fatalf("missing %s: %s", part, entry)
					}
				}
				if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Count(entry, `"operation":`) != 1 {
					t.Fatalf("duplicate/missing event: %s", entry)
				}
				for _, secret := range []string{"secret search content", "secret worker response", "private-worker-token", "secret-path", "private-internal-token"} {
					if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("leaked %s", secret)
					}
				}
			})
		}
	}
}
