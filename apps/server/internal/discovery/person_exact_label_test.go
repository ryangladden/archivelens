package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPersonRankDiagnosticsPreserveOriginalRankErrorIdentity(t *testing.T) {
	for _, detail := range []error{ErrPersonRankUnavailable, ErrPersonRankUnknown, ErrPersonRankCountMismatch, ErrPersonRankRowsInvalid} {
		if err := rankStateChanged(true, detail); !errors.Is(err, ErrStructuredEvidenceChanged) || !errors.Is(err, detail) {
			t.Fatalf("Person candidate diagnostic lost original evidence error: %v", err)
		}
		if err := rankStateChanged(false, detail); err != ErrStructuredEvidenceChanged || errors.Is(err, detail) {
			t.Fatalf("taxonomy/original-rank error identity changed: %v", err)
		}
	}
}

func TestPersonExactLabelRejectsUnservedReviewedCriteriaBeforeDatabase(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	input := personRequest(id, "author")
	input.Emotions = []ReviewedLabel{{RequestedTerm: "joy", Label: "joy", Match: "exact"}}
	for i := range input.Decisions {
		if input.Decisions[i].Criterion == "emotion" {
			input.Decisions[i].Status = "selected"
		}
	}
	if err := ValidateAssembly(input); err != nil {
		t.Fatal(err)
	}
	reader := PostgresPersonFirstPage{} // no DB: unsupported intent must fail before retrieval
	check := func(q AssemblyRequest) {
		t.Helper()
		if _, err := reader.Search(context.Background(), user, q); !errors.Is(err, ErrPersonSearchUnsupported) {
			t.Fatal("unsupported reviewed intent reached database", err)
		}
	}
	adjacent := input
	adjacent.Emotions = []ReviewedLabel{{RequestedTerm: "joy", Label: "joy", Match: "adjacent"}}
	check(adjacent)
	both := input
	both.Themes = []ReviewedLabel{{RequestedTerm: "family_life", Label: "family_life", Match: "exact"}}
	both.Decisions = append([]ReviewDecision(nil), input.Decisions...)
	for i := range both.Decisions {
		if both.Decisions[i].Criterion == "theme" {
			both.Decisions[i].Status = "selected"
		}
	}
	check(both)
	withType := input
	withType.DocumentTypes = []string{"letter"}
	withType.Decisions = append([]ReviewDecision(nil), input.Decisions...)
	for i := range withType.Decisions {
		if withType.Decisions[i].Criterion == "document_type" {
			withType.Decisions[i].Status = "selected"
		}
	}
	check(withType)
	relationship := input
	copyPerson := *input.Author
	copyPerson.RelationshipToUser = []string{"wife"}
	relationship.Author = &copyPerson
	check(relationship)
	if _, err := reader.Search(context.Background(), user, input); !errors.Is(err, ErrPersonSearchUnavailable) {
		t.Fatal("valid exact label was rejected before database", err)
	}
}
