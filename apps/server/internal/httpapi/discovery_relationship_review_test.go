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

func TestDiscoveryRelationshipReviewIsGatedDirectionalAndNeverAnEdge(t *testing.T) {
	user := uuid.New()
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	post := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-relationship", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := `{"query":"letters","reference_date":"2026-11-06","role":"mentioned","direction":"to_author","term":"author's wife","confirm_user_edit":true}`
	if got := post(build(session, nil), body, true); got.Code != http.StatusNotFound {
		t.Fatal("relationship review exposed while preview disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := post(router, body, false); got.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated relationship review accepted")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := post(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden {
		t.Fatal("required password reset did not protect relationship review")
	}
	got := post(router, body, true)
	var reviewed discovery.RelationshipReviewResult
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &reviewed) != nil ||
		reviewed.Origin != "user_edit" || reviewed.Direction != "to_author" ||
		reviewed.RequestedRelationship.Status != "exact" ||
		reviewed.RequestedRelationship.Value != "wife" ||
		reviewed.SearchReady || reviewed.CriterionCoverage != "unverified" {
		t.Fatal("reviewed relationship became verified edge or search-ready")
	}
	for _, invalid := range []string{
		strings.Replace(body, `"term":"author's wife"`, `"term":"my wife"`, 1),
		strings.Replace(body, `"direction":"to_author"`, `"direction":"to_user"`, 1),
		strings.Replace(body, `"role":"mentioned"`, `"role":"author"`, 1),
		strings.Replace(body, `"term":"author's wife"`, `"term":"wife or partner"`, 1),
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
	} {
		bad := post(router, invalid, true)
		if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), "private") {
			t.Fatal("invalid relationship direction, term or injected ID accepted")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	stale := post(build(session, NewDiscoveryHandler(service)), body, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_relationship_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") {
		t.Fatal("stale relationship review used a new reference date")
	}
}
