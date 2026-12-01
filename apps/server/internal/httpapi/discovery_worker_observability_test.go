package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

func TestAssistedWorkerHTTPBoundaryHasOneSafeAuthorizedEvent(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			status   int
			category string
			code     string
		}{
			{422, "rejected", "discovery_suggestions_unavailable"}, {401, "unauthorized", "discovery_suggestions_unavailable"},
			{503, "unavailable", "discovery_suggestions_unavailable"}, {200, "unavailable", "discovery_suggestions_invalid"},
		} {
			t.Run(level.String()+"/"+tc.category+"/"+tc.code, func(t *testing.T) {
				var output bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				calls := 0
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					if r.Header.Get("Authorization") != "Bearer secret-worker-token" {
						t.Error("worker authentication changed")
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"secret":"private-model-output"}`))
				}))
				defer upstream.Close()
				policy := loadQueryTestPolicy(t)
				handler, err := NewDiscoveryQueryV1Handler(nil, policy)
				if err != nil {
					t.Fatal(err)
				}
				handler.EnableAssistedEntry(discoveryquery.NewAssistedWorkerParser(upstream.URL, "secret-worker-token"))
				session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New()}}, time.Hour)
				router := NewRouter(nil, session, nil, nil, nil, nil, nil, "secret-internal-token", nil, WithDiscoveryQueryV1(handler))
				id := uuid.NewString()
				send := func(cookie bool) *httptest.ResponseRecorder {
					req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query/suggestions?secret-path=1", strings.NewReader(`{"query":"private search text"}`))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("X-Request-ID", id)
					if cookie {
						req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
					}
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)
					return rec
				}
				denied := send(false)
				if denied.Code != 401 || calls != 0 || strings.Contains(output.String(), `"event":"operational_failure"`) {
					t.Fatal("unauthorized request reached worker")
				}
				output.Reset()
				rec := send(true)
				var body errorBody
				expectedStatus := 503
				if tc.status == 200 {
					expectedStatus = 502
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != expectedStatus || body.Error.Code != tc.code || body.Error.RequestID != id || rec.Header().Get("X-Request-ID") != id || calls != 1 {
					t.Fatalf("response changed: status=%d body=%s", rec.Code, rec.Body.String())
				}
				entry := output.String()
				for _, part := range []string{`"operation":"discovery_suggestions"`, `"worker_category":"` + tc.category + `"`, `"worker_http_status":`, `"request_id":"` + id + `"`, `"cause_origin":"apps/server/internal/discoveryquery/assisted_worker.go:`} {
					if !strings.Contains(entry, part) {
						t.Fatalf("missing %s in %s", part, entry)
					}
				}
				if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Count(entry, `"operation":`) != 1 {
					t.Fatalf("duplicate/missing owner: %s", entry)
				}
				for _, secret := range []string{"private search text", "private-model-output", "secret-worker-token", "secret-internal-token", "secret-path", upstream.URL} {
					if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
						t.Fatalf("private data leaked: %s", secret)
					}
				}
			})
		}
	}
}
