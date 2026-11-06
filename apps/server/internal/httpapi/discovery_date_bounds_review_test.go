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

func TestDiscoveryDateBoundsReviewIsGatedExplicitAndNotSearchReady(t *testing.T) {
	user := uuid.New()
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	post := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-date-bounds", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := `{"query":"letters","reference_date":"2026-11-06","before":"1971","after":"1969","hard":true,"confirm_user_edit":true}`
	if got := post(build(session, nil), body, true); got.Code != http.StatusNotFound {
		t.Fatal("date bounds exposed with the preview off")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := post(router, body, false); got.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated date bounds accepted")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := post(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden {
		t.Fatal("password reset did not protect date bounds")
	}
	got := post(router, body, true)
	var result discovery.DateBoundsReviewResult
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &result) != nil ||
		result.Origin != "user_edit" || result.SelectedDate.Before == nil ||
		*result.SelectedDate.Before != "1971" || result.SelectedDate.After == nil ||
		*result.SelectedDate.After != "1969" || !result.SelectedDate.Hard ||
		result.SearchReady || result.CriterionCoverage != "unverified" {
		t.Fatal("absolute date review was applied as a search filter or changed")
	}
	for _, invalid := range []string{
		strings.Replace(body, `"after":"1969"`, `"after":"1971"`, 1),
		strings.Replace(body, `"before":"1971"`, `"before":"last winter"`, 1),
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":true,"model":"private"`, 1),
	} {
		bad := post(router, invalid, true)
		if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), "private") {
			t.Fatal("unsafe date bounds escaped strict review")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	stale := post(build(session, NewDiscoveryHandler(service)), body, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_date_bounds_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") {
		t.Fatal("stale calendar correction silently used a new reference date")
	}
}
