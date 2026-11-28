package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func TestDiscoveryTaxonomyReviewIsGatedUserOwnedAndNotSearchEvidence(t *testing.T) {
	user := uuid.New()
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	post := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-taxonomy", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := `{"query":"letters weighing a choice","reference_date":"2026-11-06","kind":"theme","requested_term":"choices","label":"decisions_and_tradeoffs","match":"exact","confirm_user_edit":true}`
	if got := post(build(session, nil), body, true); got.Code != http.StatusNotFound {
		t.Fatal("taxonomy review exposed while preview disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := post(router, body, false); got.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated taxonomy review accepted")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := post(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden {
		t.Fatal("required password reset did not protect taxonomy review")
	}
	got := post(router, body, true)
	var reviewed discovery.TaxonomyReviewResult
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &reviewed) != nil ||
		reviewed.Origin != "user_edit" || reviewed.TaxonomyVersion != "themes-v3" ||
		reviewed.Label != "decisions_and_tradeoffs" || reviewed.SearchReady ||
		reviewed.CriterionCoverage != "unverified" {
		t.Fatal("reviewed label became verified document evidence or search-ready")
	}
	for _, invalid := range []string{
		strings.Replace(body, `"label":"decisions_and_tradeoffs"`, `"label":"angry"`, 1),
		strings.Replace(body, `"match":"exact"`, `"match":"exact","model":"private"`, 1),
		strings.Replace(body, `"requested_term":"choices"`, `"requested_term":"private\nterm"`, 1),
	} {
		bad := post(router, invalid, true)
		if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), "private") {
			t.Fatal("unsafe label escaped deployed taxonomy/strict JSON validation")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	stale := post(build(session, NewDiscoveryHandler(service)), body, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_taxonomy_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") || strings.Contains(stale.Body.String(), "politics") {
		t.Fatal("stale taxonomy review used a new reference without confirmation")
	}
}
