package httpapi

import (
	"bytes"
	"context"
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

type invalidLegacyParser struct{}

func (invalidLegacyParser) Parse(context.Context, string, string) (discovery.WorkerResult, error) {
	return discovery.WorkerResult{}, nil
}

func TestLegacyPostHTTPValidationIsOneBoundedEvent(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			user := uuid.New()
			service := discovery.Service{Parser: invalidLegacyParser{}, Persons: discoveryPeople{owner: user, id: uuid.New()}}
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
			router := NewRouter(nil, session, nil, nil, nil, nil, nil, "secret-token", NewDiscoveryHandler(service))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret?secret-url=1", strings.NewReader(`{"query":"private query phrase"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Request-ID", uuid.NewString())
			denied := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret", strings.NewReader(`{"query":"private query phrase"}`))
			deniedRec := httptest.NewRecorder()
			router.ServeHTTP(deniedRec, denied)
			if deniedRec.Code != 401 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
				t.Fatal("unauthenticated preview produced a validation event")
			}
			logs.Reset()
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != 502 || !strings.Contains(rec.Body.String(), "invalid_discovery_interpretation") {
				t.Fatalf("legacy contract changed: %d %s", rec.Code, rec.Body.String())
			}
			entry := logs.String()
			for _, part := range []string{`"validation_stage":"legacy_provenance"`, `"validation_reason":"invalid_worker_header"`, `"cause_origin":"apps/server/internal/discovery/interpret.go:`} {
				if !strings.Contains(entry, part) {
					t.Fatalf("missing %s: %s", part, entry)
				}
			}
			if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Contains(entry, "private query phrase") || strings.Contains(entry, "secret-token") || strings.Contains(entry, "secret-url") {
				t.Fatalf("duplicate or unsafe event: %s", entry)
			}
		})
	}
}

func TestAssistedPostHTTPValidationIsOneBoundedEvent(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			handler, err := NewDiscoveryQueryV1Handler(nil, loadQueryTestPolicy(t))
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			handler.EnableAssistedEntry(assistedParserFunc(func(_ context.Context, query, date string) (discoveryquery.AssistedWorkerResult, error) {
				calls++
				worker := validAssistedContextWorker(query, date)
				worker.Inspection = nil
				return worker, nil
			}))
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New()}}, time.Hour)
			router := NewRouter(nil, session, nil, nil, nil, nil, nil, "secret-token", nil, WithDiscoveryQueryV1(handler))
			id := uuid.NewString()
			send := func(cookie bool) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query/suggestions?secret-url=1", strings.NewReader(`{"query":"private query phrase"}`))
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
			if denied.Code != 401 || calls != 0 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
				t.Fatal("unauthorized proposal reached worker")
			}
			logs.Reset()
			rec := send(true)
			var body errorBody
			if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != 502 || body.Error.RequestID != id || calls != 1 {
				t.Fatalf("changed proposal error: %d %s", rec.Code, rec.Body.String())
			}
			entry := logs.String()
			for _, part := range []string{`"validation_stage":"assisted_inspection"`, `"validation_reason":"invalid_inspection"`, `"request_id":"` + id + `"`} {
				if !strings.Contains(entry, part) {
					t.Fatalf("missing %s: %s", part, entry)
				}
			}
			if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 || strings.Contains(entry, "private query phrase") || strings.Contains(entry, "secret-token") || strings.Contains(entry, "secret-url") {
				t.Fatalf("duplicate or unsafe event: %s", entry)
			}
		})
	}
}
