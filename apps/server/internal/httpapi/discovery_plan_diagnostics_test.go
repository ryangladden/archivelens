package httpapi

import (
	"context"
	"encoding/json"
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

type planDiagnosticStub struct {
	calls int
	user  uuid.UUID
	err   error
}

func (s *planDiagnosticStub) PlanAutomaticCriteria(_ context.Context, user uuid.UUID, query string, people discovery.AutomaticPeopleStore) (discovery.AutomaticCriteriaPlan, error) {
	s.calls++
	s.user = user
	if s.err != nil {
		return discovery.AutomaticCriteriaPlan{}, s.err
	}
	result := discovery.AutomaticCriteriaPlan{Query: query, ReferenceDate: "2026-11-06", DocumentTypes: []string{"letter"},
		People:   []discovery.AutomaticPersonCriterion{{Role: "author", Name: "Ada", NameStatus: "quoted", People: []discovery.ScopedPerson{{ID: uuid.New(), Name: "Ada Example", MatchedBy: "private_alias"}}}},
		Unserved: []string{"unresolved_date"}, SemanticQuery: "moving"}
	if query == "letters I wrote" {
		result.People = nil
		result.SelfAuthorProposal = &discovery.ScopedPerson{ID: uuid.New(), Name: "Ada Example", MatchedBy: "self_designation"}
		result.Unserved = []string{"self_authorship_requires_confirmation"}
	}
	return result, nil
}

type planPeopleStub struct{}

func (planPeopleStub) ByName(context.Context, uuid.UUID, string) (discovery.ScopedPeople, error) {
	return discovery.ScopedPeople{}, nil
}
func (planPeopleStub) ByUserRelationship(context.Context, uuid.UUID, string) (discovery.ScopedPeople, error) {
	return discovery.ScopedPeople{}, nil
}

func TestPlanDiagnosticIssuesDoNotHideKnownUnservedClauses(t *testing.T) {
	before := "1990"
	people := make([]discovery.ScopedPerson, 13)
	for i := range people {
		people[i].ID = uuid.New()
	}
	plan := discovery.AutomaticCriteriaPlan{Date: &discovery.DateIntent{Before: &before}, ScopeLimited: true,
		Unserved: []string{"unsupported_medium", "person_scope_limited"}, People: []discovery.AutomaticPersonCriterion{
			{Role: "author", People: people}, {Role: "mentioned", DocumentDependent: true},
		}}
	codes := planDiagnosticIssues(plan)
	for _, code := range []string{"unsupported_medium", "person_scope_limited", "date_retrieval_not_run", "bounded_person_scope_not_served", "no_permitted_person_scope", "document_dependent_relationship_not_served"} {
		found := false
		for _, item := range codes {
			if item == code {
				found = true
			}
		}
		if !found {
			t.Fatal("unserved clause omitted from diagnostic", code, codes)
		}
	}
	count := 0
	for _, item := range codes {
		if item == "person_scope_limited" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("scope cap appeared more than once", codes)
	}
}

func TestPlanDiagnosticsIsSeparatelyGatedAuthenticatedAndNeverReturnsDocuments(t *testing.T) {
	id := uuid.New()
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: id}}, time.Hour)
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: id, PasswordResetRequired: true}}, time.Hour)
	stub := &planDiagnosticStub{}
	h := NewDiscoveryHandler(discovery.Service{})
	path := "/api/v1/discovery/plan-diagnostics"
	call := func(service *auth.Service, handler *DiscoveryHandler, body string, signed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		NewRouter(nil, service, nil, nil, nil, nil, nil, "internal", handler).ServeHTTP(w, req)
		return w
	}
	if got := call(session, nil, `{"query":"letters by Ada"}`, true); got.Code != http.StatusNotFound {
		t.Fatal("preview-off route exposed", got.Code)
	}
	if got := call(session, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusNotFound {
		t.Fatal("diagnostics-off route exposed", got.Code)
	}
	h.EnablePlanDiagnostics(stub, planPeopleStub{})
	statusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/discovery/status", nil)
	statusRequest.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
	status := httptest.NewRecorder()
	NewRouter(nil, session, nil, nil, nil, nil, nil, "internal", h).ServeHTTP(status, statusRequest)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"plan_diagnostics_enabled":true`) || !strings.Contains(status.Body.String(), `"search_ready":false`) {
		t.Fatal("gated status implied search readiness or hid diagnostics", status.Code, status.Body.String())
	}
	if got := call(session, h, `{"query":"letters by Ada"}`, false); got.Code != http.StatusUnauthorized {
		t.Fatal("anonymous diagnostic accepted", got.Code)
	}
	if got := call(reset, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusForbidden {
		t.Fatal("password reset bypassed", got.Code)
	}
	for _, input := range []string{`{"query":"A","query":"B"}`, `{"query":[],"extra":true}`} {
		if got := call(session, h, input, true); got.Code != http.StatusBadRequest {
			t.Fatal("invalid body accepted", got.Code, got.Body.String())
		}
	}
	if stub.calls != 0 {
		t.Fatal("invalid or unauthorized request ran the model")
	}
	got := call(session, h, `{"query":"letters by Ada"}`, true)
	var data map[string]any
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &data) != nil || stub.calls != 1 || stub.user != id ||
		data["search_ready"] != false || data["document_retrieval_ran"] != false || data["criterion_coverage"] != "unverified" ||
		strings.Contains(got.Body.String(), "document_id") || strings.Contains(got.Body.String(), "excerpt") ||
		!strings.Contains(got.Body.String(), `"matched_by":"private_alias"`) {
		t.Fatal("diagnostic disclosed results or lost current scoped plan", got.Code, got.Body.String())
	}
	self := call(session, h, `{"query":"letters I wrote"}`, true)
	if self.Code != http.StatusOK || !strings.Contains(self.Body.String(), `"matched_by":"self_designation"`) ||
		!strings.Contains(self.Body.String(), `"self_authorship_requires_confirmation"`) || strings.Contains(self.Body.String(), `"search_ready":true`) {
		t.Fatal("rechecked self proposal was omitted or made search-ready", self.Code, self.Body.String())
	}
	stub.err = discovery.ErrStructuredEvidenceChanged
	if got := call(session, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "request_id") {
		t.Fatal("stale scope not classified", got.Code, got.Body.String())
	}
	stub.err = discovery.ErrWorkerUnavailable
	if got := call(session, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusServiceUnavailable || strings.Contains(got.Body.String(), "private dependency") {
		t.Fatal("worker outage was reported as a plan", got.Code, got.Body.String())
	}
	stub.err = discovery.ErrInvalidInterpretation
	if got := call(session, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusBadGateway {
		t.Fatal("invalid provider interpretation was accepted", got.Code)
	}
	stub.err = errors.New("private dependency details")
	if got := call(session, h, `{"query":"letters by Ada"}`, true); got.Code != http.StatusInternalServerError || strings.Contains(got.Body.String(), "private dependency") {
		t.Fatal("dependency error leaked", got.Code, got.Body.String())
	}
}
