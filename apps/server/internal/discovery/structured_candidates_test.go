package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestStructuredCandidateInputRejectsUnsupportedOrUnboundedIntent(t *testing.T) {
	for _, query := range []StructuredCandidateQuery{
		{}, {DocumentType: "audio"}, {DocumentType: "book"},
		{DocumentTypes: []string{}}, {DocumentTypes: []string{"audio"}},
		{DocumentTypes: []string{"letter", "letter"}}, {DocumentTypes: []string{"letter", "journal", "letter"}},
		{DocumentType: "letter", DocumentTypes: []string{"journal"}},
		{AuthorRelationship: "self"}, {AuthorRelationship: "family"},
		{AuthorRelationships: []string{}}, {AuthorRelationships: []string{"wife", "wife"}},
		{AuthorRelationship: "wife", AuthorRelationships: []string{"mother"}},
		{MentionRelationshipsToUser: []string{"family"}}, {MentionRelationshipsToAuthor: []string{"reversed"}},
		{AuthorRelationship: "My Wife"},
		{AuthorRelationship: "wife", RelationshipClassVersion: RelationshipClassVersion},
		{MentionRelationshipToAuthor: "self"},
		{AuthorID: uuid.New()}, {MentionID: uuid.New()},
		{AuthorName: "Private"}, {MentionName: "Private"},
	} {
		if query.validate() != ErrInvalidCandidate {
			t.Fatalf("invalid candidate input accepted: %+v", query)
		}
	}
	for _, query := range []StructuredCandidateQuery{
		{DocumentType: "letter"}, {DocumentTypes: []string{"letter", "journal"}}, {AuthorID: uuid.New(), AuthorName: "Author"}, {AuthorRelationship: "wife"}, {MentionID: uuid.New(), MentionName: "Mention"},
		{AuthorRelationship: "family", RelationshipClassVersion: RelationshipClassVersion},
		{AuthorRelationships: []string{"wife", "family"}, RelationshipClassVersion: RelationshipClassVersion},
		{MentionRelationshipsToUser: []string{"sister", "wife"}},
		{MentionRelationshipsToAuthor: []string{"daughter", "sister"}},
		{MentionRelationshipToAuthor: "family", RelationshipClassVersion: RelationshipClassVersion},
		{MentionRelationshipToUser: "sister"},
	} {
		if err := query.validate(); err != nil {
			t.Fatalf("valid input rejected: %v", err)
		}
	}
	store := PostgresStructuredCandidates{}
	if _, err := store.FindStructuredCandidates(context.Background(), uuid.Nil, StructuredCandidateQuery{DocumentType: "letter"}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing user was accepted")
	}
	if _, err := store.FindStructuredCandidates(context.Background(), uuid.New(), StructuredCandidateQuery{DocumentType: "letter"}); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("missing store was misclassified")
	}
}
