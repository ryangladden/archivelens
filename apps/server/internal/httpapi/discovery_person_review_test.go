package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type reviewPeople struct {
	owner, visible uuid.UUID
	allowed        bool
	fail           bool
	calls          int
}

func (*reviewPeople) Candidates(context.Context, uuid.UUID, string) ([]uuid.UUID, error) {
	return nil, errors.New("review must not list candidates")
}

func (p *reviewPeople) CanSelect(_ context.Context, user uuid.UUID, name string, id uuid.UUID) (bool, error) {
	p.calls++
	if p.fail {
		return false, errors.New("private dependency detail")
	}
	return p.allowed && user == p.owner && name == "Ada" && id == p.visible, nil
}

func TestDiscoveryPersonReviewRequiresCurrentPermissionAndNeverGrantsSearch(t *testing.T) {
	user, visible, hidden := uuid.New(), uuid.New(), uuid.New()
	people := &reviewPeople{owner: user, visible: visible, allowed: true}
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"), Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	request := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-person", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := fmt.Sprintf(`{"query":"letters","reference_date":"2026-11-06","role":"author","name":"Ada","person_id":%q,"confirm_user_edit":true}`, visible)
	if got := request(build(session, nil), body, true); got.Code != http.StatusNotFound || people.calls != 0 {
		t.Fatal("Person review exposed with preview disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := request(router, body, false); got.Code != http.StatusUnauthorized || people.calls != 0 {
		t.Fatal("unauthenticated Person review accessed candidates")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := request(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden || people.calls != 0 {
		t.Fatal("password-reset-required user accessed candidates")
	}
	accepted := request(router, body, true)
	var selected discovery.PersonReviewResult
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &selected) != nil ||
		selected.PersonID != visible || selected.ReviewVersion != discovery.PersonReviewVersion ||
		selected.Origin != "user_edit" || selected.SearchReady || selected.CriterionCoverage != "unverified" ||
		people.calls != 1 {
		t.Fatal("accessible user-selected Person was not permission checked")
	}
	bad := request(router, strings.Replace(body, visible.String(), hidden.String(), 1), true)
	if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), hidden.String()) || people.calls != 2 {
		t.Fatal("inaccessible Person ID leaked through review")
	}
	people.allowed = false
	bad = request(router, body, true)
	if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), visible.String()) || people.calls != 3 {
		t.Fatal("revoked Person remained reviewable")
	}
	before := people.calls
	bad = request(router, strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1), true)
	if bad.Code != http.StatusBadRequest || people.calls != before {
		t.Fatal("malformed review reached Person store")
	}
	people.fail = true
	bad = request(router, body, true)
	if bad.Code != http.StatusInternalServerError || !strings.Contains(bad.Body.String(), "request_id") ||
		strings.Contains(bad.Body.String(), "private dependency detail") || people.calls != before+1 {
		t.Fatal("Person-store outage was disguised as no match or leaked details")
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	before = people.calls
	stale := request(build(session, NewDiscoveryHandler(service)), body, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_person_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") || people.calls != before {
		t.Fatal("stale Person review reached the Person store")
	}
}
