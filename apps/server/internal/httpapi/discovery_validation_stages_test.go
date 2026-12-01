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
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestUnknownDiscoveryValidationLabelsCannotEnterHTTPEvents(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.Use(RequestID(), RequestOutcome())
			router.GET("/test", func(c *gin.Context) {
				writeErrorWithCause(c, 502, "invalid_discovery_interpretation", "Discovery interpretation could not be validated.",
					&diagnostics.ValidationFailure{Stage: "private query phrase", Reason: "private proposal text", Cause: errors.New("private worker output")})
			})
			id := uuid.NewString()
			req := httptest.NewRequest(http.MethodGet, "/test?secret-query=1", nil)
			req.Header.Set("X-Request-ID", id)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			entry := logs.String()
			if rec.Code != 502 || !strings.Contains(entry, `"validation_stage":"unknown"`) || !strings.Contains(entry, `"validation_reason":"unknown"`) || !strings.Contains(entry, `"request_id":"`+id+`"`) || strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Count(entry, `"event":"request_outcome"`) != 1 {
				t.Fatalf("invalid diagnostic owner: %s", entry)
			}
			for _, secret := range []string{"private query phrase", "private proposal text", "private worker output", "secret-query"} {
				if strings.Contains(entry, secret) || strings.Contains(rec.Body.String(), secret) {
					t.Fatalf("unsafe validation event contained %q", secret)
				}
			}
		})
	}
}

func TestDiscoveryValidationLogLabelsArePairAllowlisted(t *testing.T) {
	for _, tc := range []struct{ stage, reason string }{
		{"assisted_inspection", "invalid_worker_header"},
		{"private query phrase", "private proposal text"},
		{"legacy_anchor", "invalid_date_range"},
	} {
		if stage, reason := safeDiscoveryValidation(tc.stage, tc.reason); stage != "unknown" || reason != "unknown" {
			t.Fatal("untrusted validation labels entered operational event")
		}
	}
	cause := &diagnostics.ValidationFailure{Stage: "legacy_anchor", Reason: "unquoted_phrase", Cause: discovery.ErrInvalidInterpretation}
	if stage, reason := safeDiscoveryValidation(cause.Stage, cause.Reason); stage != cause.Stage || reason != cause.Reason {
		t.Fatal("known validation branch was lost")
	}
}

type legacyValidationParser struct {
	result discovery.WorkerResult
	calls  *int
}

func (p legacyValidationParser) Parse(context.Context, string, string) (discovery.WorkerResult, error) {
	*p.calls++
	return p.result, nil
}

func assertSingleDiscoveryValidation(t *testing.T, rec *httptest.ResponseRecorder, logs string, id string, stage, reason, origin, code string) {
	t.Helper()
	var body errorBody
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != 502 || body.Error.Code != code || body.Error.RequestID != id || rec.Header().Get("X-Request-ID") != id {
		t.Fatalf("changed 502 contract: %d %s", rec.Code, rec.Body.String())
	}
	for _, part := range []string{`"validation_stage":"` + stage + `"`, `"validation_reason":"` + reason + `"`, `"cause_origin":"apps/server/internal/` + origin + `:`, `"request_id":"` + id + `"`} {
		if !strings.Contains(logs, part) {
			t.Fatalf("missing %s: %s", part, logs)
		}
	}
	if strings.Count(logs, `"event":"operational_failure"`) != 1 || strings.Count(logs, `"event":"request_outcome"`) != 1 || strings.Count(logs, `"validation_stage":`) != 1 {
		t.Fatalf("duplicate validation owner: %s", logs)
	}
	for _, secret := range []string{"private query phrase", "private worker output", "private proposal text", "private dependency detail", "private-token", "secret-query", `"inspection":`} {
		if strings.Contains(logs, secret) || strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("secret leaked: %s", secret)
		}
	}
}

func TestAssistedTranslationHTTPDistinctStagesAndPermissionOrder(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name, stage, reason string
			change              func(*discoveryquery.AssistedWorkerResult)
		}{
			{"intent", "assisted_intent", "invalid_shape", func(w *discoveryquery.AssistedWorkerResult) { w.AssistedCriteria.AuthorNames = nil }},
			{"provenance", "assisted_provenance", "invalid_worker_header", func(w *discoveryquery.AssistedWorkerResult) { w.ModelVersion = "private worker output" }},
			{"interpretation", "assisted_interpretation", "invalid_shape", func(w *discoveryquery.AssistedWorkerResult) { w.Interpretation.SemanticQuery = "private worker output" }},
			{"inspection", "assisted_inspection", "invalid_inspection", func(w *discoveryquery.AssistedWorkerResult) { w.Inspection = nil }},
			{"mapping", "assisted_mapping", "invalid_relationship_field", func(w *discoveryquery.AssistedWorkerResult) {
				w.AssistedCriteria.Relationships = []discoveryquery.AssistedRelationshipProposal{{Field: "private_field", Value: "sister", SourcePhrase: "private proposal text"}}
				output, _ := json.Marshal(w.AssistedCriteria)
				w.Inspection[0].Output = output
			}},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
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
					w := validAssistedContextWorker(query, date)
					tc.change(&w)
					return w, nil
				}))
				handler.assistedNow = func() time.Time { return time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC) }
				user := auth.User{ID: uuid.New()}
				session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
				reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user.ID, PasswordResetRequired: true}}, time.Hour)
				id := uuid.NewString()
				request := func(s *auth.Service, cookie bool, body string) *httptest.ResponseRecorder {
					router := NewRouter(nil, s, nil, nil, nil, nil, nil, "private-token", nil, WithDiscoveryQueryV1(handler))
					req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query/suggestions?secret-query=1", strings.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("X-Request-ID", id)
					if cookie {
						req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
					}
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)
					return rec
				}
				if rec := request(session, false, `not-json private query phrase`); rec.Code != 401 || calls != 0 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
					t.Fatal("unauthenticated suggestion reached worker")
				}
				logs.Reset()
				if rec := request(reset, true, `not-json private query phrase`); rec.Code != 403 || calls != 0 || strings.Contains(logs.String(), `"event":"operational_failure"`) {
					t.Fatal("password-reset suggestion reached worker")
				}
				logs.Reset()
				rec := request(session, true, `{"query":"private query phrase"}`)
				if calls != 1 {
					t.Fatal("suggestion did not call worker exactly once")
				}
				assertSingleDiscoveryValidation(t, rec, logs.String(), id, tc.stage, tc.reason, "discoveryquery/assisted_translation.go", "discovery_suggestions_invalid")
			})
		}
	}
}

func TestLegacyPersonLookupFailureDoesNotBecomeValidationFailure(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			query := "letters by Ada private query phrase"
			w := validAssistedContextWorker(query, "2026-02-03").WorkerResult
			name := "Ada"
			w.Interpretation.Author = &discovery.PersonIntent{Name: &name}
			w.Interpretation.SemanticQuery = "private worker output"
			calls := 0
			user := uuid.New()
			service := discovery.Service{Parser: legacyValidationParser{result: w, calls: &calls}, Persons: unavailableDiscoveryPeople{}}
			session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
			router := NewRouter(nil, session, nil, nil, nil, nil, nil, "private-token", NewDiscoveryHandler(service))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret?secret-query=1", strings.NewReader(`{"query":"`+query+`"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Request-ID", uuid.NewString())
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != 500 || calls != 1 || strings.Contains(logs.String(), `"validation_stage"`) || strings.Count(logs.String(), `"event":"operational_failure"`) != 1 || strings.Count(logs.String(), `"event":"request_outcome"`) != 1 || strings.Contains(logs.String(), "private dependency detail") || strings.Contains(rec.Body.String(), "private dependency detail") {
				t.Fatalf("Person lookup was misclassified: status=%d logs=%s", rec.Code, logs.String())
			}
		})
	}
}

func TestLegacyValidationHTTPDistinctStagesAndPersonFailure(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name, stage, reason string
			change              func(*discovery.WorkerResult)
		}{
			{"provenance", "legacy_provenance", "invalid_worker_header", func(w *discovery.WorkerResult) { w.ModelVersion = "private worker output" }},
			{"criteria", "legacy_criteria", "invalid_criteria", func(w *discovery.WorkerResult) { w.Interpretation.DocumentTypes = []string{"private worker output"} }},
			{"anchor", "legacy_anchor", "unquoted_phrase", func(w *discovery.WorkerResult) {
				w.Interpretation.UnsupportedMediumPhrases = []string{"private worker output"}
			}},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var logs bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				w := validAssistedContextWorker("private query phrase", "2026-02-03").WorkerResult
				w.Interpretation.SemanticQuery = "private worker output" // valid nonempty review-only intent
				tc.change(&w)
				calls := 0
				user := uuid.New()
				service := discovery.Service{Parser: legacyValidationParser{result: w, calls: &calls}, Persons: discoveryPeople{owner: user, id: uuid.New()}}
				session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
				router := NewRouter(nil, session, nil, nil, nil, nil, nil, "private-token", NewDiscoveryHandler(service))
				req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/interpret?secret-query=1", strings.NewReader(`{"query":"private query phrase"}`))
				req.Header.Set("Content-Type", "application/json")
				id := uuid.NewString()
				req.Header.Set("X-Request-ID", id)
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if calls != 1 {
					t.Fatal("legacy parser not called once")
				}
				assertSingleDiscoveryValidation(t, rec, logs.String(), id, tc.stage, tc.reason, "discovery/interpret.go", "invalid_discovery_interpretation")
			})
		}
	}
}
