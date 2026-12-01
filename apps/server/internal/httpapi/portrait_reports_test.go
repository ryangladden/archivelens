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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

type portraitReportStore struct {
	persons.Store
	person            persons.Person
	visible, editable bool
	checks, updates   int
}

func (s *portraitReportStore) Get(_ context.Context, _, id uuid.UUID) (persons.Person, error) {
	if !s.visible || id != s.person.ID {
		return persons.Person{}, persons.ErrNotFound
	}
	return s.person, nil
}
func (s *portraitReportStore) CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	s.checks++
	return s.editable, nil
}
func (s *portraitReportStore) PreparePortrait(context.Context, uuid.UUID, uuid.UUID, string) error {
	s.updates++
	return nil
}

type portraitReportStorage struct{ persons.Storage }

func (portraitReportStorage) PresignPut(context.Context, string, string) (string, time.Time, error) {
	return "https://private-signed-url", time.Now().Add(time.Minute), nil
}

func TestPortraitReportsAuthorizationStateAndSeparateVariants(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			user := auth.User{ID: uuid.New(), Role: "user"}
			personID := uuid.New()
			store := &portraitReportStore{person: persons.Person{ID: personID, PortraitState: "pending", PortraitFilename: "secret-filename.webp", PortraitMIMEType: "image/webp"}, visible: true, editable: true}
			handler := NewPersonHandler(persons.NewService(store, portraitReportStorage{}, nil, 0))
			session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
			router := NewRouter(nil, session, nil, nil, handler, nil, &InternalJobHandler{}, "private-internal-token", nil)
			url := "/api/v1/persons/" + personID.String() + "/portrait-upload-failure-report?secret-query=1"
			call := func(body string, authorized bool) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				if authorized {
					req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec
			}
			prepareReq := httptest.NewRequest(http.MethodPost, "/api/v1/persons/"+personID.String()+"/portrait-upload", nil)
			prepareReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
			prepareRec := httptest.NewRecorder()
			router.ServeHTTP(prepareRec, prepareReq)
			var prepared struct {
				AttemptID uuid.UUID `json:"upload_attempt_id"`
			}
			if err := json.Unmarshal(prepareRec.Body.Bytes(), &prepared); err != nil || prepareRec.Code != 200 || prepared.AttemptID == uuid.Nil || handler.portraitReports.tickets[prepared.AttemptID] == nil {
				t.Fatalf("preparation missing issued attempt: %d %s", prepareRec.Code, prepareRec.Body.String())
			}
			store.updates = 0 // preparation mutated pending state by design; reports must not
			ticket := prepared.AttemptID
			report := func(variant, phase, category string, status string) string {
				return `{"upload_attempt_id":"` + ticket.String() + `","variant":"` + variant + `","phase":"` + phase + `","category":"` + category + `"` + status + `}`
			}
			full := report("portrait", "put", "http_rejected", `,"http_status":403`)
			for _, state := range []string{"created", "pending", "available", "rejected"} {
				store.person.PortraitState = state
				for _, role := range []struct {
					name              string
					visible, editable bool
					status            int
				}{{"reader", true, false, 403}, {"revoked", true, false, 403}, {"invisible", false, false, 404}} {
					store.visible, store.editable = role.visible, role.editable
					before := store.checks
					for _, body := range []string{full, "{private image bytes"} {
						response := call(body, true)
						if response.Code != role.status {
							t.Fatalf("%s/%s: %d", state, role.name, response.Code)
						}
					}
					expected := before
					if role.visible {
						expected += 2
					}
					if store.checks != expected {
						t.Fatal("permission must precede body and ticket")
					}
				}
				if strings.Contains(logs.String(), `"event":"client_observed_portrait_upload_failure"`) {
					t.Fatal("unauthorized report logged")
				}
			}
			store.person.PortraitState = "pending"
			store.visible, store.editable = true, true
			if got := call(full, false); got.Code != 401 {
				t.Fatalf("unauthenticated: %d", got.Code)
			}
			for _, tc := range []struct {
				body   string
				status int
			}{
				{full, 204}, {full, 409}, {report("thumbnail", "preflight_or_network", "fetch_rejected", ""), 204},
				{report("", "confirmation", "confirmation_unknown", ""), 204},
				{report("", "confirmation", "confirmation_unknown", ""), 409},
				{`{"upload_attempt_id":"` + uuid.New().String() + `","variant":"portrait","phase":"put","category":"http_rejected","http_status":403}`, 404},
				{report("thumbnail", "put", "http_rejected", `,"http_status":201`), 400},
				{report("thumbnail", "put", "http_rejected", `,"http_status":403,"signed_url":"secret"`), 400},
			} {
				if got := call(tc.body, true); got.Code != tc.status {
					t.Fatalf("report status %d want %d: %s", got.Code, tc.status, got.Body.String())
				}
			}
			if strings.Count(logs.String(), `"event":"client_observed_portrait_upload_failure"`) != 3 || store.updates != 0 {
				t.Fatalf("event count or portrait state changed: %s", logs.String())
			}
			for _, part := range []string{ticket.String(), personID.String(), `"variant":"portrait"`, `"variant":"thumbnail"`, `"http_status":403`, `"category":"confirmation_unknown"`} {
				if !strings.Contains(logs.String(), part) {
					t.Fatalf("missing %s: %s", part, logs.String())
				}
			}
			for _, secret := range []string{"secret-query", "private image", "secret-filename", "private-signed-url", "private-internal-token"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("secret leaked %s", secret)
				}
			}
			// State changes never make an expired or rejected PUT a fresh success.
			store.person.PortraitState = "available"
			ticket2 := handler.portraitReports.prepare(user.ID, personID, time.Now().Add(time.Minute))
			if got := call(strings.Replace(full, ticket.String(), ticket2.String(), 1), true); got.Code != 409 {
				t.Fatalf("available portrait PUT report: %d", got.Code)
			}
			availableConfirmation := strings.Replace(report("", "confirmation", "confirmation_unknown", ""), ticket.String(), ticket2.String(), 1)
			if got := call(availableConfirmation, true); got.Code != 204 {
				t.Fatalf("confirmation may remain uncertain after state transition: %d", got.Code)
			}
			expired := handler.portraitReports.prepare(user.ID, personID, time.Now().Add(-time.Second))
			if got := call(strings.Replace(availableConfirmation, ticket2.String(), expired.String(), 1), true); got.Code != 404 {
				t.Fatalf("expired ticket accepted: %d", got.Code)
			}
			// Global bounds are independent of the portrait state and never mutate it.
			handler.portraitReports.mu.Lock()
			handler.portraitReports.count = 120
			handler.portraitReports.mu.Unlock()
			limited := handler.portraitReports.prepare(user.ID, personID, time.Now().Add(time.Minute))
			store.person.PortraitState = "pending"
			if got := call(strings.Replace(full, ticket.String(), limited.String(), 1), true); got.Code != 429 {
				t.Fatalf("global report bound: %d", got.Code)
			}
		})
	}
}
