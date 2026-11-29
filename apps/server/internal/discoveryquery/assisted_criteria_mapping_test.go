package discoveryquery

import (
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func TestAssistedCriteriaConflictsNeverEnterScalarFields(t *testing.T) {
	query := "a loosely worded request"
	worker := assistedWorker(query)
	worker.AssistedCriteria.Relationships = []AssistedRelationshipProposal{
		{Field: "authors.relationship_to_user", Value: "sister", SourcePhrase: "my sister"},
		{Field: "authors.relationship_to_user", Value: "mother", SourcePhrase: "my mother"},
	}
	worker.AssistedCriteria.DocumentTypes = []AssistedValueProposal{
		{Value: "letter", SourcePhrase: "letters"}, {Value: "journal", SourcePhrase: "journals"},
	}
	refreshAssistedInspection(&worker, query, "2026-02-03")
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatal(err)
	}
	if proposal.ProposedCriteria.Authors.RelationshipToUser != "" || proposal.ProposedCriteria.DocumentType != "" ||
		!hasAssistedField(proposal, "authors.relationship_to_user", "unresolved", "multiple_values_need_manual_review") ||
		!hasAssistedField(proposal, "document_type", "unresolved", "multiple_values_need_manual_review") {
		t.Fatalf("scalar conflicts were not visibly unresolved: %#v", proposal)
	}
}

func TestAssistedRelationshipFieldOrderIsDeterministic(t *testing.T) {
	query := "a loosely worded request"
	worker := assistedWorker(query)
	worker.AssistedCriteria.Relationships = []AssistedRelationshipProposal{
		{Field: "mentions.relationship_to_author", Value: "mother"},
		{Field: "authors.relationship_to_user", Value: "sister"},
		{Field: "mentions.relationship_to_user", Value: "grandfather"},
	}
	refreshAssistedInspection(&worker, query, "2026-02-03")
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{}
	for _, field := range proposal.Fields {
		switch field.Field {
		case "authors.relationship_to_user", "mentions.relationship_to_user", "mentions.relationship_to_author":
			fields = append(fields, field.Field)
		}
	}
	want := []string{"authors.relationship_to_user", "mentions.relationship_to_user", "mentions.relationship_to_author"}
	if len(fields) != len(want) {
		t.Fatalf("relationship fields=%#v, want %#v", fields, want)
	}
	for index := range want {
		if fields[index] != want[index] {
			t.Fatalf("relationship field order=%#v, want %#v", fields, want)
		}
	}
}

func TestAssistedTaxonomyTierDoesNotRequirePhraseOrGoSemanticMapping(t *testing.T) {
	query := "Find anything relevant to the author's account of relocation"
	worker := assistedWorker(query)
	worker.Interpretation.Themes = []discovery.TaxonomyIntent{{
		RequestedTerm: "the author's account of relocation", Label: "moving_relocation", Match: "adjacent",
		Reason: "whole-query decision-model suggestion",
	}}
	refreshAssistedInspection(&worker, query, "2026-02-03")
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatalf("whole-query taxonomy proposal was vetoed by Go: %v", err)
	}
	if len(proposal.ProposedCriteria.Themes.Adjacent) != 1 || proposal.ProposedCriteria.Themes.Adjacent[0] != "moving_relocation" {
		t.Fatalf("taxonomy proposal was not retained: %#v", proposal.ProposedCriteria.Themes)
	}
}
