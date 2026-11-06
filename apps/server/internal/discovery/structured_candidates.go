package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

// StructuredCandidateQuery is internal typed input, not a browser request or
// parser output. The caller must revalidate any reviewed Person before using
// candidates and must not treat an absent edge as a negative document fact.
// Dates and classification evidence are not implemented by this initial slice.
type StructuredCandidateQuery struct {
	AuthorID           uuid.UUID
	AuthorRelationship string // exact stored to-user direction; no class expansion
	MentionID          uuid.UUID
	DocumentType       string
}

func (q StructuredCandidateQuery) validate() error {
	if q.AuthorID == uuid.Nil && q.AuthorRelationship == "" && q.MentionID == uuid.Nil && q.DocumentType == "" {
		return ErrInvalidCandidate
	}
	if q.DocumentType != "" && q.DocumentType != "letter" && q.DocumentType != "journal" {
		return ErrInvalidCandidate
	}
	if q.AuthorRelationship != "" {
		canonical, ok := persons.CanonicalRelationshipTerm(q.AuthorRelationship)
		if !ok || canonical != q.AuthorRelationship {
			return ErrInvalidCandidate
		}
	}
	return nil
}

type StructuredCandidateStore interface {
	// Permission predicates precede independent SQL source limits and
	// preferred-document exclusion. No public API calls this yet.
	FindStructuredCandidates(context.Context, uuid.UUID, StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error)
}
