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
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

func TestRealWorkerHTTP200PostValidationKeepsOneSafeOwner(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, assisted := range []bool{true, false} {
			name := "legacy"
			if assisted {
				name = "assisted"
			}
			t.Run(level.String()+"/"+name, func(t *testing.T) {
				var output bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				calls := 0
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					if r.Header.Get("Authorization") != "Bearer private-token" {
						t.Error("worker authentication lost")
					}
					w.Header().Set("Content-Type", "application/json")
					if !assisted {
						_, _ = w.Write([]byte(`{"interpretation_version":"private worker output"}`))
						return
					}
					var input struct {
						Query         string `json:"query"`
						ReferenceDate string `json:"reference_date"`
					}
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Error("worker request malformed")
					}
					worker := validAssistedContextWorker(input.Query, input.ReferenceDate)
					worker.Inspection = nil
					_ = json.NewEncoder(w).Encode(worker)
				}))
				defer upstream.Close()
				user := uuid.New()
				session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
				var router http.Handler
				path, stage, reason, origin, code := "/api/v1/discovery/interpret", "legacy_provenance", "invalid_worker_header", "discovery/interpret.go", "invalid_discovery_interpretation"
				if assisted {
					handler, err := NewDiscoveryQueryV1Handler(nil, loadQueryTestPolicy(t))
					if err != nil {
						t.Fatal(err)
					}
					handler.EnableAssistedEntry(discoveryquery.NewAssistedWorkerParser(upstream.URL, "private-token"))
					handler.assistedNow = func() time.Time { return time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC) }
					router = NewRouter(nil, session, nil, nil, nil, nil, nil, "internal-private", nil, WithDiscoveryQueryV1(handler))
					path, stage, reason, origin, code = "/api/v1/discovery/query/suggestions", "assisted_inspection", "invalid_inspection", "discoveryquery/assisted_translation.go", "discovery_suggestions_invalid"
				} else {
					service := discovery.Service{Parser: discovery.NewWorkerParser(upstream.URL, "private-token"), Persons: discoveryPeople{owner: user, id: uuid.New()}}
					router = NewRouter(nil, session, nil, nil, nil, nil, nil, "internal-private", NewDiscoveryHandler(service))
				}
				req := httptest.NewRequest(http.MethodPost, path+"?secret-query=1", strings.NewReader(`{"query":"private query phrase"}`))
				req.Header.Set("Content-Type", "application/json")
				id := uuid.NewString()
				req.Header.Set("X-Request-ID", id)
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if calls != 1 {
					t.Fatalf("worker called %d times", calls)
				}
				assertSingleDiscoveryValidation(t, rec, output.String(), id, stage, reason, origin, code)
				if strings.Contains(output.String(), "private worker output") || strings.Contains(output.String(), "internal-private") || strings.Contains(output.String(), upstream.URL) {
					t.Fatal("worker content or URL leaked")
				}
			})
		}
	}
}
