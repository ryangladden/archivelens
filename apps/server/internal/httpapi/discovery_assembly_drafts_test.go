package httpapi

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type httpDraftStore struct {
	owner, id uuid.UUID
	data      []byte
	calls     int
}

func (s *httpDraftStore) Create(_ context.Context, u, id uuid.UUID, data []byte) error {
	s.owner = u
	s.id = id
	s.data = append([]byte(nil), data...)
	return nil
}
func (s *httpDraftStore) Get(_ context.Context, u, id uuid.UUID) ([]byte, error) {
	s.calls++
	if u != s.owner || id != s.id || s.data == nil {
		return nil, discovery.ErrAssemblyDraftNotFound
	}
	return s.data, nil
}
func (s *httpDraftStore) List(_ context.Context, user uuid.UUID, before *time.Time, beforeID uuid.UUID, limit int) ([]discovery.AssemblyDraftSummary, error) {
	if user != s.owner || s.data == nil {
		return []discovery.AssemblyDraftSummary{}, nil
	}
	return []discovery.AssemblyDraftSummary{{ID: s.id, CreatedAt: time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC)}}, nil
}

func (s *httpDraftStore) Delete(_ context.Context, u, id uuid.UUID) (bool, error) {
	if u != s.owner || id != s.id || s.data == nil {
		return false, nil
	}
	s.data = nil
	return true, nil
}

func TestDiscoverySavedReviewRequiresCurrentPermissionBeforeReturningPrivateInput(t *testing.T) {
	user, other, id := uuid.New(), uuid.New(), uuid.New()
	people := &reviewPeople{owner: user, visible: id, allowed: true}
	store := &httpDraftStore{}
	day := time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC)
	s := discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"), Persons: people, Drafts: store, Now: func() time.Time { return day }}
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(authService *auth.Service, h *DiscoveryHandler) http.Handler {
		return NewRouter(nil, authService, nil, nil, nil, nil, nil, "internal", h)
	}
	call := func(router http.Handler, method, path, body string, signed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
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
		DocumentTypes: []string{"letter"}, Emotions: []discovery.ReviewedLabel{}, Themes: []discovery.ReviewedLabel{}, ConfirmUserReview: true}
	encoded, _ := json.Marshal(input)
	body := string(encoded)
	path := "/api/v1/discovery/reviews"
	if got := call(build(session, nil), http.MethodPost, path, body, true); got.Code != http.StatusNotFound {
		t.Fatal("drafts exposed while preview disabled")
	}
	router := build(session, NewDiscoveryHandler(s))
	if got := call(router, http.MethodPost, path, body, false); got.Code != http.StatusUnauthorized || people.calls != 0 {
		t.Fatal("unauthenticated draft saved")
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if got := call(build(reset, NewDiscoveryHandler(s)), http.MethodPost, path, body, true); got.Code != http.StatusForbidden || people.calls != 0 {
		t.Fatal("password-reset draft saved")
	}
	created := call(router, http.MethodPost, path, body, true)
	var saved discovery.SavedAssembly
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &saved) != nil || saved.ID == uuid.Nil || saved.Review.SearchReady {
		t.Fatal("draft save failed")
	}
	listing := call(router, http.MethodGet, path+"?limit=1", "", true)
	var page discovery.AssemblyDraftPage
	if listing.Code != http.StatusOK || json.Unmarshal(listing.Body.Bytes(), &page) != nil ||
		len(page.Drafts) != 1 || page.Drafts[0].ID != saved.ID ||
		strings.Contains(listing.Body.String(), "Ada") || strings.Contains(listing.Body.String(), "letters") {
		t.Fatal("private draft listing exposed saved query or identity")
	}
	for _, bad := range []string{"?cursor=bad", "?limit=0", "?limit=51", "?limit=1&limit=2", "?private=foo"} {
		if got := call(router, http.MethodGet, path+bad, "", true); got.Code != http.StatusBadRequest {
			t.Fatal("invalid listing reached storage")
		}
	}
	if got := call(router, http.MethodGet, path, "", false); got.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated draft listing succeeded")
	}
	if got := call(build(reset, NewDiscoveryHandler(s)), http.MethodGet, path, "", true); got.Code != http.StatusForbidden {
		t.Fatal("password-reset user listed draft metadata")
	}
	day = day.AddDate(0, 0, 1)
	uri := path + "/" + saved.ID.String()
	if got := call(router, http.MethodGet, uri, "", false); got.Code != http.StatusUnauthorized || store.calls != 0 {
		t.Fatal("unauthenticated user opened draft")
	}
	if got := call(build(reset, NewDiscoveryHandler(s)), http.MethodGet, uri, "", true); got.Code != http.StatusForbidden || store.calls != 0 {
		t.Fatal("password-reset user opened draft")
	}
	opened := call(router, http.MethodGet, uri, "", true)
	var record discovery.OpenedAssembly
	if opened.Code != http.StatusOK || json.Unmarshal(opened.Body.Bytes(), &record) != nil || record.Input.ReferenceDate != "2026-11-06" ||
		record.Input.Author.PersonID != id.String() || record.Review.SearchReady || people.calls != 2 {
		t.Fatal("frozen, private review failed to reopen")
	}
	otherSession := auth.NewService(discoveryAuthStore{user: auth.User{ID: other}}, time.Hour)
	if got := call(build(otherSession, NewDiscoveryHandler(s)), http.MethodGet, path, "", true); got.Code != http.StatusOK || strings.Contains(got.Body.String(), saved.ID.String()) {
		t.Fatal("another user listed draft metadata")
	}
	if got := call(build(otherSession, NewDiscoveryHandler(s)), http.MethodGet, uri, "", true); got.Code != http.StatusNotFound || strings.Contains(got.Body.String(), id.String()) {
		t.Fatal("another user opened private draft")
	}
	people.allowed = false
	revoked := call(router, http.MethodGet, uri, "", true)
	if revoked.Code != http.StatusConflict || strings.Contains(revoked.Body.String(), id.String()) || strings.Contains(revoked.Body.String(), "Ada") ||
		!strings.Contains(revoked.Body.String(), "request_id") {
		t.Fatal("revoked Person escaped saved review")
	}
	before := store.calls
	if got := call(router, http.MethodGet, path+"/not-a-uuid", "", true); got.Code != http.StatusNotFound || store.calls != before {
		t.Fatal("malformed ID reached storage")
	}
	if got := call(build(otherSession, NewDiscoveryHandler(s)), http.MethodDelete, uri, "", true); got.Code != http.StatusNotFound {
		t.Fatal("other user deleted draft")
	}
	if got := call(router, http.MethodDelete, uri, "", true); got.Code != http.StatusNoContent {
		t.Fatal("owner cannot delete draft")
	}
	if got := call(router, http.MethodGet, uri, "", true); got.Code != http.StatusNotFound {
		t.Fatal("deleted draft readable")
	}
}
