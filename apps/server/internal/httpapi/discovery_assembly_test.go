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

func TestDiscoveryAssemblyIsGatedAndRechecksSelectedPersonOnEveryRequest(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	people := &reviewPeople{owner: user, visible: id, allowed: true}
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"), Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, h *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", h)
	}
	post := func(router http.Handler, body string, signed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/assemble-review", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	decisions := []discovery.ReviewDecision{}
	for _, category := range []string{"author", "mentioned_people", "document_type", "date_or_time", "medium", "emotion", "theme", "semantic_context"} {
		status := "not_requested"
		if category == "author" || category == "document_type" {
			status = "selected"
		}
		decisions = append(decisions, discovery.ReviewDecision{Criterion: category, Status: status})
	}
	input := discovery.AssemblyRequest{Query: "letters by Ada", ReferenceDate: "2026-11-06", Decisions: decisions,
		Author: &discovery.ReviewedPerson{Name: "Ada", PersonID: id.String()}, Mentioned: []discovery.ReviewedPerson{},
		DocumentTypes: []string{"letter"}, Emotions: []discovery.ReviewedLabel{}, Themes: []discovery.ReviewedLabel{},
		ConfirmUserReview: true}
	encoded, _ := json.Marshal(input)
	body := string(encoded)
	if got := post(build(session, nil), body, true); got.Code != http.StatusNotFound || people.calls != 0 {
		t.Fatal("assembly exposed while preview disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := post(router, body, false); got.Code != http.StatusUnauthorized || people.calls != 0 {
		t.Fatal("unauthenticated assembly accessed Person store")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := post(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden || people.calls != 0 {
		t.Fatal("password reset required user assembled review")
	}
	got := post(router, body, true)
	var result discovery.AssemblyResult
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &result) != nil || result.SearchReady || result.NeedsReview ||
		result.CriterionCoverage != "unverified" || result.ReviewVersion != discovery.AssemblyVersion || people.calls != 1 {
		t.Fatal("assembly became search-ready or skipped permission")
	}
	people.allowed = false
	got = post(router, body, true)
	if got.Code != http.StatusBadRequest || strings.Contains(got.Body.String(), id.String()) || people.calls != 2 {
		t.Fatal("revoked Person remained accessible in assembled response")
	}
	invalid := strings.Replace(body, `"status":"selected"`, `"status":"not_requested"`, 1)
	got = post(router, invalid, true)
	if got.Code != http.StatusBadRequest || people.calls != 2 {
		t.Fatal("inconsistent categories reached Person store")
	}
	people.fail = true
	got = post(router, body, true)
	if got.Code != http.StatusInternalServerError || !strings.Contains(got.Body.String(), "request_id") ||
		strings.Contains(got.Body.String(), "private dependency detail") {
		t.Fatal("Person store outage leaked or became a missing identity")
	}
}
