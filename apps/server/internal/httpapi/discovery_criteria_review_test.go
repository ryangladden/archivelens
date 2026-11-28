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

func TestDiscoveryOmittedTypeCanBeEditedWithoutRepeatingModelOrGrantingSearch(t *testing.T) {
	userID := uuid.New()
	calls := 0
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer worker-secret" {
			t.Error("unauthenticated query reached worker")
		}
		_, _ = w.Write([]byte(`{"interpretation_version":"discovery-interpretation-v8","emotion_taxonomy_version":"emotions-v2","theme_taxonomy_version":"themes-v3","taxonomy_hash":"9ac77c03466f67c59bfb040dc43de223ccc66b927c157920b7eceab975ede3f5","model_provider":"ollama","decision_model_provider":"ollama","model":"test","model_version":"` + strings.Repeat("a", 64) + `","decision_model":"test","decision_model_version":"` + strings.Repeat("b", 64) + `","gate_yes_threshold":0.5,"interpretation":{"semantic_query":"politics"}}`))
	}))
	defer worker.Close()
	service := discovery.Service{Parser: discovery.NewWorkerParser(worker.URL, "worker-secret"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID}}, time.Hour)
	router := NewRouter(nil, session, nil, nil, nil, nil, nil, "internal", NewDiscoveryHandler(service))
	post := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	preview := post("/api/v1/discovery/interpret", `{"query":"letters about politics"}`)
	var understood discovery.Result
	if preview.Code != http.StatusOK || json.Unmarshal(preview.Body.Bytes(), &understood) != nil ||
		calls != 1 || understood.ClarificationRequired || len(understood.ReviewChecklist) != 8 ||
		understood.ReviewChecklist[2].Status != "no_proposal" ||
		understood.SearchReady || understood.ReferenceDate != "2026-11-06" {
		t.Fatal("worker type omission was silently treated as complete")
	}
	edit := post("/api/v1/discovery/review-criteria", `{"query":"letters about politics","reference_date":"2026-11-06","document_types":["letter"],"semantic_query":"politics","confirm_user_edit":true}`)
	var corrected discovery.CriteriaReviewResult
	if edit.Code != http.StatusOK || json.Unmarshal(edit.Body.Bytes(), &corrected) != nil ||
		calls != 1 || corrected.Origin != "user_edit" || corrected.CriterionCoverage != "unverified" ||
		corrected.SearchReady || len(corrected.DocumentTypes) != 1 || corrected.DocumentTypes[0] != "letter" {
		t.Fatal("explicit type correction reran model or became a search grant")
	}
}

func TestDiscoveryCriteriaReviewIsGatedSessionScopedAndNotSearchReady(t *testing.T) {
	userID := uuid.New()
	service := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"),
		Persons: unavailableDiscoveryPeople{},
		Now:     func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID}}, time.Hour)
	build := func(s *auth.Service, handler *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", handler)
	}
	request := func(router http.Handler, body string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/review-criteria", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signedIn {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := `{"query":"letters about politics","reference_date":"2026-11-06","document_types":["letter"],"semantic_query":"politics","confirm_user_edit":true}`
	if got := request(build(session, nil), body, true); got.Code != http.StatusNotFound {
		t.Fatal("criteria review exposed with preview disabled")
	}
	router := build(session, NewDiscoveryHandler(service))
	if got := request(router, body, false); got.Code != http.StatusUnauthorized || !strings.Contains(got.Body.String(), "request_id") {
		t.Fatal("criteria review accepted unauthenticated request")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID, PasswordResetRequired: true}}, time.Hour)
	if got := request(build(reset, NewDiscoveryHandler(service)), body, true); got.Code != http.StatusForbidden {
		t.Fatal("criteria review ignored required password reset")
	}
	got := request(router, body, true)
	var result discovery.CriteriaReviewResult
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &result) != nil ||
		result.ReviewVersion != discovery.CriteriaReviewVersion || result.Origin != "user_edit" ||
		result.SearchReady || result.CriterionCoverage != "unverified" ||
		len(result.DocumentTypes) != 1 || result.DocumentTypes[0] != "letter" || result.SemanticQuery != "politics" {
		t.Fatal("review-only user correction became model/Person evidence or search-ready")
	}
	for _, bad := range []string{
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(body, `"semantic_query":"politics"`, `"semantic_query":"private\ncontent"`, 1),
	} {
		failure := request(router, bad, true)
		if failure.Code != http.StatusBadRequest || strings.Contains(failure.Body.String(), "private") {
			t.Fatal("untrusted edited criterion escaped validation or leaked in error")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	stale := request(build(session, NewDiscoveryHandler(service)), body, true)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "discovery_criteria_review_expired") ||
		!strings.Contains(stale.Body.String(), "request_id") || strings.Contains(stale.Body.String(), "politics") {
		t.Fatal("stale criteria review silently changed its reference date or leaked query")
	}
}
