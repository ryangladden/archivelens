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

func TestDiscoveryDateReviewIsGatedAuthenticatedAndNeverSearchReady(t *testing.T) {
	user := uuid.New()
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	request := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-date", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	input := `{"query":"letters from last month","reference_date":"2026-11-06","phrase":"last month","decision":"accept"}`
	if got := request(build(session, nil), input, true); got.Code != http.StatusNotFound {
		t.Fatal("date review exposed while preview is disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := request(router, input, false); got.Code != http.StatusUnauthorized || !strings.Contains(got.Body.String(), "request_id") {
		t.Fatal("unauthenticated date review reached the service")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := request(build(reset, NewDiscoveryHandler(service)), input, true); got.Code != http.StatusForbidden {
		t.Fatal("password reset did not protect date review")
	}
	accepted := request(router, input, true)
	var result discovery.DateReviewResult
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &result) != nil ||
		result.ReviewVersion != discovery.DateReviewVersion || result.SearchReady ||
		result.CriterionCoverage != "unverified" || result.SelectedDate == nil ||
		result.Proposal.CalendarPeriod != "2026-10" || *result.SelectedDate.Before != "2026-11-01" {
		t.Fatal("date review failed to re-derive a review-only interval")
	}
	rejected := request(router, strings.Replace(input, `"decision":"accept"`, `"decision":"reject"`, 1), true)
	if rejected.Code != http.StatusOK || json.Unmarshal(rejected.Body.Bytes(), &result) != nil ||
		result.SelectedDate != nil || result.SearchReady {
		t.Fatal("rejected suggestion still retained a date")
	}
	for _, body := range []string{
		strings.Replace(input, `"last month"`, `"last year"`, 1),
		strings.Replace(input, `"phrase":"last month"`, `"phrase":"last month","phrase":"last year"`, 1),
		strings.Replace(input, `"decision":"accept"`, `"decision":"accept","before":"2027"`, 1),
	} {
		bad := request(router, body, true)
		if bad.Code != http.StatusBadRequest || strings.Contains(bad.Body.String(), "last month") {
			t.Fatal("invalid date review leaked details or became a filter")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	stale := request(build(session, NewDiscoveryHandler(service)), input, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_date_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") || strings.Contains(stale.Body.String(), "last month") {
		t.Fatal("stale date review silently changed UTC period or leaked query")
	}
}
