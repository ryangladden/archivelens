package discovery

import (
	"testing"

	"github.com/google/uuid"
)

func TestReviewedAuthorORRequiresSamePermittedRoleAndDirectedMentionEdge(t *testing.T) {
	ada, bea, cy, doc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: ada, AuthorName: "Ada", MentionID: cy, MentionName: "Cy", MentionRelationshipToAuthor: "sister"}
	alt := first
	alt.AuthorID, alt.AuthorName = bea, "Bea"
	q := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{alt}}
	if err := validateMentionAlternatives(q); err != nil {
		t.Fatal(err)
	}
	evidence := StructuredEvidence{DocumentID: doc, People: []ConfirmedAssociation{{PersonID: bea, Role: "author"}, {PersonID: cy, Role: "mention"}},
		Edges: []ConfirmedEdge{{FromPersonID: bea, ToPersonID: cy, Relationship: "sister", Scope: "to_author"}}}
	checks, err := EvaluateStructuredRoleMetadata(evidence, q, q.Metadata, nil)
	if err != nil || len(checks) != 3 || checks[0].Criterion != ScoreAuthor || checks[0].SelectionIndex != 0 || checks[0].Status != "unknown" ||
		checks[1].Criterion != ScoreMention || checks[1].Status != "verified" ||
		checks[2].Criterion != ScoreAuthor || checks[2].SelectionIndex != 1 || checks[2].Status != "verified" {
		t.Fatalf("second permitted author failed OR or mentioned edge credited to wrong author: %+v %v", checks, err)
	}
	evidence.Edges[0].FromPersonID = cy // reversed, not the associated author
	checks, err = EvaluateStructuredRoleMetadata(evidence, q, q.Metadata, nil)
	if err != nil || checks[1].Status != "unknown" || checks[2].Status != "verified" {
		t.Fatal("reversed edge became verified", checks, err)
	}
	evidence.Edges = nil
	evidence.People[0].Role = "mention" // no confirmed author association
	checks, err = EvaluateStructuredRoleMetadata(evidence, q, q.Metadata, nil)
	if err != nil || checks[1].Status != "unknown" || checks[2].Status != "unknown" {
		t.Fatal("unconfirmed author role became preferred", checks, err)
	}
	dee := uuid.New()
	secondMention := first
	secondMention.MentionID, secondMention.MentionName = dee, "Dee"
	cross := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{alt}, MentionAlternatives: []StructuredCandidateQuery{secondMention}}
	if err := validateMentionAlternatives(cross); err != nil {
		t.Fatal(err)
	}
	evidence.Edges = []ConfirmedEdge{{FromPersonID: bea, ToPersonID: dee, Relationship: "sister", Scope: "to_author"}}
	evidence.People = []ConfirmedAssociation{{PersonID: bea, Role: "author"}, {PersonID: dee, Role: "mention"}}
	checks, err = EvaluateStructuredRoleMetadata(evidence, cross, cross.Metadata, nil)
	if err != nil || len(checks) != 4 || checks[1].Status != "unknown" || checks[2].Status != "verified" || checks[3].SelectionIndex != 1 || checks[3].Status != "verified" {
		t.Fatal("alternate author/alternate mention crossing lost or credited to first mention", checks, err)
	}
	alt.AuthorID = ada
	if err := validateMentionAlternatives(StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{alt}}); err != ErrInvalidCandidate {
		t.Fatal("duplicated selected author accepted", err)
	}
}
