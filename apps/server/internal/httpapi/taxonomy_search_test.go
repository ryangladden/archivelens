package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type fakeTaxonomySearch struct {
	owner uuid.UUID
	calls int
	page  discovery.TaxonomySearchPage
	err   error
}

func (f *fakeTaxonomySearch) SearchExactTaxonomy(_ context.Context, owner uuid.UUID, theme, emotion string, size int) (discovery.TaxonomySearchPage, error) {
	f.calls++
	f.owner = owner
	return f.page, f.err
}
func (f *fakeTaxonomySearch) ContinueExactTaxonomy(_ context.Context, owner uuid.UUID, ticket string) (discovery.TaxonomySearchPage, error) {
	f.calls++
	f.owner = owner
	return f.page, f.err
}
func TestTaxonomySearchHTTPGateValidationAndSafeOutcomes(t *testing.T) {
	user := uuid.New()
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	mock := &fakeTaxonomySearch{page: discovery.TaxonomySearchPage{Scope: "limited_taxonomy_evidence", Leads: []discovery.TaxonomyLead{}}}
	build := func(enabled bool, reset bool) http.Handler {
		service := session
		if reset {
			service = auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
		}
		if enabled {
			return NewRouter(nil, service, nil, nil, nil, nil, nil, "internal", nil, WithTaxonomySearch(NewTaxonomySearchHandler(mock)))
		}
		return NewRouter(nil, service, nil, nil, nil, nil, nil, "internal", nil)
	}
	post := func(router http.Handler, body string, signed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/taxonomy-search", strings.NewReader(body))
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if w := post(build(false, false), `{"theme":"family_life"}`, true); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := post(build(true, false), `{"theme":"family_life"}`, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := post(build(true, true), `{"theme":"family_life"}`, true); w.Code != 403 {
		t.Fatal(w.Code)
	}
	for _, body := range []string{`{}`, `{"theme":"family_life","person":"x"}`, `{"theme":"family_life"} {}`, `{"theme":3}`, `{"cursor":"not-a-ticket"}`, `{"theme":"family_life","page_size":21}`, `{"theme":null,"emotion":"joy"}`, `{"theme":"joy","theme":"family_life"}`, `{"cursor":null}`, `{"theme":"family_life","emotion":""}`, `{"theme":"family_life","page_size":null}`} {
		if w := post(build(true, false), body, true); w.Code != 400 {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	if mock.calls != 0 {
		t.Fatal("unauthorized or malformed request reached service")
	}
	if w := post(build(true, false), `{"theme":"family_life"}`, true); w.Code != 200 || !strings.Contains(w.Body.String(), `"leads":[]`) || !strings.Contains(w.Body.String(), `"next_cursor":null`) || mock.owner != user {
		t.Fatal(w.Code, w.Body.String())
	}
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{discovery.ErrTaxonomyUnsupported, 422, "unsupported_taxonomy"},
		{discovery.ErrAutomaticCriteriaUnserved, 409, "taxonomy_work_limit"},
		{discovery.ErrTaxonomyWorkLimit, 409, "taxonomy_work_limit"},
		{discovery.ErrTaxonomyEvidenceUnavailable, 503, "taxonomy_evidence_unavailable"},
		{discovery.ErrStructuredEvidenceChanged, 409, "taxonomy_restart"},
		{discovery.ErrAutomaticWindowInvalid, 410, "taxonomy_cursor_unavailable"},
		{errors.New("private database dependency"), 503, "taxonomy_evidence_unavailable"},
	}
	for _, tc := range cases {
		mock.err = tc.err
		w := post(build(true, false), `{"emotion":"joy"}`, true)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "private database dependency") || strings.Contains(w.Body.String(), `"leads"`) {
			t.Fatal(tc.code, w.Code, w.Body.String())
		}
	}
}
