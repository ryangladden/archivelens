package discovery

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func statusFor(checklist []ReviewCriterion, criterion string) string {
	for _, item := range checklist {
		if item.Criterion == criterion {
			return item.Status
		}
	}
	return "missing"
}

func TestReviewChecklistNeverTreatsMissingProposalAsAbsentIntent(t *testing.T) {
	items := reviewChecklist(Interpretation{})
	if len(items) != 8 {
		t.Fatal("review omitted a criterion category")
	}
	for _, item := range items {
		if item.Status != "no_proposal" {
			t.Fatal("missing proposal was misreported as coverage")
		}
	}
	q := Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my sister"}},
		Mentioned:     []PersonIntent{{RelationshipToUser: []string{"my wife"}}},
		DocumentTypes: []string{"letter"}, UnresolvedTimePhrases: []string{"last year"},
		UnsupportedMediumPhrases: []string{"audio interview"},
		Emotions:                 []TaxonomyIntent{{Label: "angry"}}, Themes: []TaxonomyIntent{{Label: "moving_relocation"}},
		SemanticQuery: "moving"}
	for _, item := range reviewChecklist(q) {
		if item.Status != "proposal_present" {
			t.Fatal("worker proposal disappeared from review checklist")
		}
	}
}

func TestReviewChecklistUsesGoValidatedProposalsNotUntrustedWorkerFilters(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Emotions = nil
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "journals about moving west")
	if err != nil || result.ReviewContractVersion != ReviewContractVersion ||
		result.CriterionCoverage != "unverified" || result.SearchReady ||
		statusFor(result.ReviewChecklist, "document_type") != "no_proposal" ||
		statusFor(result.ReviewChecklist, "date_or_time") != "no_proposal" ||
		statusFor(result.ReviewChecklist, "semantic_context") != "proposal_present" {
		t.Fatal("unanchored worker type/date became a reviewable validated filter", err)
	}
	// Even a schema-valid, zero-clarification interpretation can omit a literal
	// user-requested type; the checklist must expose the missing proposal.
	parsed.Interpretation.DocumentTypes = nil
	parsed.Interpretation.Date = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters about moving west")
	if err != nil || result.ClarificationRequired ||
		statusFor(result.ReviewChecklist, "document_type") != "no_proposal" ||
		result.CriterionCoverage != "unverified" || result.SearchReady {
		t.Fatal("omitted requested type was treated as complete", err)
	}
	parsed.Interpretation.UnresolvedTimePhrases = []string{"last year"}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "journals from last year")
	if err != nil || result.Interpretation.Date != nil ||
		statusFor(result.ReviewChecklist, "date_or_time") != "proposal_present" ||
		result.SearchReady {
		t.Fatal("quoted unresolved time was mistaken for an approved date", err)
	}
}
