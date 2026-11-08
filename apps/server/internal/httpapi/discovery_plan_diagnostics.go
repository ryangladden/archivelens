package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type discoveryPlanService interface {
	PlanAutomaticCriteria(context.Context, uuid.UUID, string, discovery.AutomaticPeopleStore) (discovery.AutomaticCriteriaPlan, error)
}

// EnablePlanDiagnostics is called only when BOTH operator flags are enabled.
// This endpoint never executes document, classification or ANN readers.
func (h *DiscoveryHandler) EnablePlanDiagnostics(service discoveryPlanService, people discovery.AutomaticPeopleStore) {
	if service != nil && people != nil {
		h.planner, h.planPeople = service, people
	}
}
func (h *DiscoveryHandler) PlanDiagnosticsEnabled() bool {
	return h != nil && h.planner != nil && h.planPeople != nil
}

type planScopedPerson struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	MatchedBy string    `json:"matched_by"`
}
type planPersonDiagnostic struct {
	Role              string                   `json:"role"`
	Position          int                      `json:"position"`
	Name              string                   `json:"name"`
	NameStatus        string                   `json:"name_status"`
	People            []planScopedPerson       `json:"people"`
	Relations         []planRelationDiagnostic `json:"relationships"`
	Limited           bool                     `json:"limited"`
	DocumentDependent bool                     `json:"document_dependent"`
}
type planRelationDiagnostic struct {
	Raw         string `json:"raw"`
	Direction   string `json:"direction"`
	Value       string `json:"value"`
	Status      string `json:"status"`
	PeopleCount int    `json:"people_count"`
	Limited     bool   `json:"limited"`
}
type planTaxonomyDiagnostic struct {
	RequestedTerm string `json:"requested_term"`
	Label         string `json:"label"`
	Match         string `json:"match"`
}
type planDateDiagnostic struct {
	Before *string `json:"before"`
	After  *string `json:"after"`
	Hard   bool    `json:"hard"`
}
type planDiagnosticResponse struct {
	Version              string                   `json:"version"`
	ReferenceDate        string                   `json:"reference_date"`
	DocumentTypes        []string                 `json:"document_types"`
	Emotions             []planTaxonomyDiagnostic `json:"emotions"`
	Themes               []planTaxonomyDiagnostic `json:"themes"`
	SemanticQuery        string                   `json:"semantic_query"`
	Date                 *planDateDiagnostic      `json:"date"`
	People               []planPersonDiagnostic   `json:"people"`
	SelfAuthorProposal   *planScopedPerson        `json:"self_author_proposal"`
	ScopeLimited         bool                     `json:"scope_limited"`
	Unserved             []string                 `json:"unserved"`
	CriterionCoverage    string                   `json:"criterion_coverage"`
	SearchReady          bool                     `json:"search_ready"`
	DocumentRetrievalRan bool                     `json:"document_retrieval_ran"`
}

// PlanDiagnostics makes a FRESH, permission-scoped automatic interpretation,
// not a saved-review search. Sequential Person checks are not an atomic HTTP
// result authorization; no archive document evidence is read or returned.
func (h *DiscoveryHandler) PlanDiagnostics(c *gin.Context) {
	if !h.PlanDiagnosticsEnabled() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	query, err := discovery.ParseInterpretRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	plan, err := h.planner.PlanAutomaticCriteria(c.Request.Context(), authenticatedUser(c).ID, query, h.planPeople)
	switch {
	case errors.Is(err, discovery.ErrInvalidQuery):
		writeValidationError(c, map[string]string{"query": "Enter a query of 1 to 200 characters."})
		return
	case errors.Is(err, discovery.ErrWorkerUnavailable):
		writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_interpretation_unavailable", "Discovery interpretation is temporarily unavailable.", err)
		return
	case errors.Is(err, discovery.ErrStructuredEvidenceChanged):
		writeErrorWithCause(c, http.StatusConflict, "discovery_person_scope_changed", "Person access changed. Try the query again.", err)
		return
	case errors.Is(err, discovery.ErrInvalidInterpretation), errors.Is(err, discovery.ErrInvalidAutomaticPeople):
		writeErrorWithCause(c, http.StatusBadGateway, "invalid_discovery_interpretation", "Discovery interpretation could not be validated.", err)
		return
	case err != nil:
		writeInternalError(c, err, "Discovery plan diagnostic could not be completed.")
		return
	}
	out := planDiagnosticResponse{Version: "discovery-plan-diagnostic-v1", ReferenceDate: plan.ReferenceDate,
		DocumentTypes: append([]string{}, plan.DocumentTypes...), Emotions: []planTaxonomyDiagnostic{},
		Themes: []planTaxonomyDiagnostic{}, SemanticQuery: plan.SemanticQuery,
		People: []planPersonDiagnostic{}, ScopeLimited: plan.ScopeLimited, Unserved: planDiagnosticIssues(plan),
		CriterionCoverage: "unverified", SearchReady: false, DocumentRetrievalRan: false}
	for _, v := range plan.Emotions {
		out.Emotions = append(out.Emotions, planTaxonomyDiagnostic{v.RequestedTerm, v.Label, v.Match})
	}
	for _, v := range plan.Themes {
		out.Themes = append(out.Themes, planTaxonomyDiagnostic{v.RequestedTerm, v.Label, v.Match})
	}
	if plan.Date != nil {
		out.Date = &planDateDiagnostic{Before: plan.Date.Before, After: plan.Date.After, Hard: plan.Date.Hard}
	}
	if plan.SelfAuthorProposal != nil {
		out.SelfAuthorProposal = &planScopedPerson{ID: plan.SelfAuthorProposal.ID, Name: plan.SelfAuthorProposal.Name, MatchedBy: plan.SelfAuthorProposal.MatchedBy}
	}
	for _, criterion := range plan.People {
		item := planPersonDiagnostic{Role: criterion.Role, Position: criterion.Position, Name: criterion.Name, NameStatus: criterion.NameStatus,
			People: []planScopedPerson{}, Relations: []planRelationDiagnostic{},
			Limited: criterion.Limited, DocumentDependent: criterion.DocumentDependent}
		for _, person := range criterion.People {
			item.People = append(item.People, planScopedPerson{ID: person.ID, Name: person.Name, MatchedBy: person.MatchedBy})
		}
		for _, rel := range criterion.Relations {
			item.Relations = append(item.Relations, planRelationDiagnostic{Raw: rel.Raw, Direction: rel.Direction,
				Value: rel.Value, Status: rel.Status, PeopleCount: len(rel.People), Limited: rel.Limited})
		}
		out.People = append(out.People, item)
	}
	c.JSON(http.StatusOK, out)
}

func planDiagnosticIssues(plan discovery.AutomaticCriteriaPlan) []string {
	issues := append([]string{}, plan.Unserved...)
	add := func(code string) {
		for _, existing := range issues {
			if existing == code {
				return
			}
		}
		issues = append(issues, code)
	}
	if plan.Date != nil {
		add("date_retrieval_not_run")
	}
	if plan.ScopeLimited {
		add("person_scope_limited")
	}
	authors, mentions := 0, 0
	for _, person := range plan.People {
		if person.DocumentDependent {
			add("document_dependent_relationship_not_checked")
		} else if len(person.People) == 0 {
			add("no_permitted_person_scope")
		}
		if person.Role == "author" {
			authors += len(person.People)
		} else if person.Role == "mentioned" {
			mentions += len(person.People)
		}
	}
	if authors > 12 || mentions > 12 {
		add("bounded_person_scope_not_served")
	}
	return issues
}
