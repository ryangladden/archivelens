package discovery

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestStructuredMetadataCriteriaRequireSameConfirmedRoleAndDirectedEdge(t *testing.T) {
	doc, self, writer, otherAuthor, mention := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	date := time.Date(1965, 5, 2, 0, 0, 0, 0, time.UTC)
	before := "1970"
	intent := &DateIntent{Before: &before}
	evidence := StructuredEvidence{DocumentID: doc, DocumentType: "letter", DocumentDate: &date, DatePrecision: "day",
		People: []ConfirmedAssociation{{PersonID: writer, Role: "author"}, {PersonID: otherAuthor, Role: "author"}, {PersonID: mention, Role: "mention"}},
		Edges: []ConfirmedEdge{{FromPersonID: self, ToPersonID: writer, Relationship: "wife", Scope: "to_user"},
			{FromPersonID: self, ToPersonID: mention, Relationship: "daughter", Scope: "to_user"},
			{FromPersonID: otherAuthor, ToPersonID: mention, Relationship: "sister", Scope: "to_author"}}}
	q := &StructuredCandidateQuery{AuthorID: writer, AuthorName: "Writer", AuthorRelationship: "family", RelationshipClassVersion: RelationshipClassVersion,
		MentionID: mention, MentionName: "Mention", MentionRelationshipToUser: "daughter", MentionRelationshipToAuthor: "sister", DocumentType: "letter", Date: intent}
	result, err := EvaluateStructuredMetadata(evidence, q, intent)
	if err != nil || len(result) != 4 || result[0].Status != "verified" || result[1].Status != "unknown" || result[2].Status != "verified" || result[3].Status != "verified" {
		t.Fatalf("unrelated author's edge incorrectly satisfied mention: %+v %v", result, err)
	}
	evidence.Edges = append(evidence.Edges, ConfirmedEdge{FromPersonID: writer, ToPersonID: mention, Relationship: "sister", Scope: "to_author"})
	result, err = EvaluateStructuredMetadata(evidence, q, intent)
	if err != nil || result[1].Status != "verified" {
		t.Fatalf("confirmed directed edge missed: %+v %v", result, err)
	}
	evidence.PeopleLimited = true
	evidence.People = evidence.People[:2] // mention is outside the authorized cap
	result, err = EvaluateStructuredMetadata(evidence, q, intent)
	if err != nil || result[1].Status != "unknown" {
		t.Fatal("truncated associations became a verified nonmatch", result, err)
	}
	evidence.DocumentDate = nil
	evidence.DatePrecision = ""
	result, err = EvaluateStructuredMetadata(evidence, q, intent)
	if err != nil || result[3].Status != "unknown" {
		t.Fatal("unknown soft date treated as verified", result, err)
	}
	hard := &DateIntent{Before: &before, Hard: true}
	q.Date = hard
	if _, err = EvaluateStructuredMetadata(evidence, q, hard); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("missing hard date slipped past candidate filter", err)
	}
	storedYear := time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
	evidence.DocumentDate = &storedYear
	evidence.DatePrecision = "year"
	overlap := "1969-10-10"
	q.Date = &DateIntent{Before: &overlap}
	result, err = EvaluateStructuredMetadata(evidence, q, q.Date)
	if err != nil || result[3].Status != "unknown" {
		t.Fatalf("year overlap was mistaken for a known day: %+v %v", result, err)
	}
	q.Date = &DateIntent{Before: &overlap, Hard: true}
	if _, err = EvaluateStructuredMetadata(evidence, q, q.Date); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("hard date accepted partially overlapping year", err)
	}
}

func TestStructuredMetadataRelationshipAlternativesStayDirectional(t *testing.T) {
	writer, mention, self, doc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	e := StructuredEvidence{DocumentID: doc, People: []ConfirmedAssociation{{PersonID: writer, Role: "author"}, {PersonID: mention, Role: "mention"}},
		Edges: []ConfirmedEdge{{FromPersonID: self, ToPersonID: writer, Scope: "to_user", Relationship: "wife"},
			{FromPersonID: writer, ToPersonID: mention, Scope: "to_author", Relationship: "sister"}}}
	q := &StructuredCandidateQuery{AuthorRelationships: []string{"wife", "mother"},
		MentionRelationshipsToUser: []string{"wife", "sister"}, MentionRelationshipsToAuthor: []string{"sister", "daughter"}}
	checks, err := EvaluateStructuredMetadata(e, q, nil)
	if err != nil || len(checks) != 2 || checks[0].Status != "verified" || checks[1].Status != "unknown" {
		t.Fatalf("one edge incorrectly satisfied both directions: %+v %v", checks, err)
	}
	e.Edges = append(e.Edges, ConfirmedEdge{FromPersonID: self, ToPersonID: mention, Scope: "to_user", Relationship: "sister"})
	checks, err = EvaluateStructuredMetadata(e, q, nil)
	if err != nil || checks[1].Status != "verified" {
		t.Fatal("authorized alternatives missed a directed match", checks, err)
	}
}

func TestStructuredMetadataTwoReviewedTypesAreOneBoundedCriterion(t *testing.T) {
	q := &StructuredCandidateQuery{DocumentTypes: []string{"letter", "journal"}}
	for _, kind := range []string{"letter", "journal"} {
		got, err := EvaluateStructuredMetadata(StructuredEvidence{DocumentID: uuid.New(), DocumentType: kind}, q, nil)
		if err != nil || len(got) != 1 || got[0].Criterion != ScoreType || got[0].Status != "verified" {
			t.Fatalf("one reviewed type was lost: %s %+v %v", kind, got, err)
		}
	}
	got, err := EvaluateStructuredMetadata(StructuredEvidence{DocumentID: uuid.New(), DocumentType: "unknown"}, q, nil)
	if err != nil || len(got) != 1 || got[0].Status != "unknown" {
		t.Fatal("unsupported stored type became a proven negative", got, err)
	}
}

func TestStructuredMetadataUnknownAssociationsDoNotProveAbsence(t *testing.T) {
	e := StructuredEvidence{DocumentID: uuid.New(), DocumentType: "journal"}
	q := &StructuredCandidateQuery{AuthorRelationship: "wife", MentionRelationshipToAuthor: "sister", DocumentType: "letter"}
	got, err := EvaluateStructuredMetadata(e, q, nil)
	if err != nil || len(got) != 3 || got[0].Status != "unknown" || got[1].Status != "unknown" || got[2].Status != "not_matched" {
		t.Fatalf("missing identities inferred as negatives: %+v %v", got, err)
	}
}
