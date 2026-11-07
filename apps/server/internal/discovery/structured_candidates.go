package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

// StructuredCandidateQuery is internal typed input, not a browser request or
// parser output. The caller must revalidate any reviewed Person before using
// candidates and must not treat an absent edge as a negative document fact.
// Dates and classification evidence are separate, still-internal sources.
type StructuredCandidateQuery struct {
	AuthorID                    uuid.UUID
	AuthorName                  string // selected canonical name or current private alias, required with ID
	AuthorRelationship          string // exact stored term or versioned family class, to user
	MentionID                   uuid.UUID
	MentionName                 string // selected canonical name or current private alias, required with ID
	MentionRelationshipToUser   string
	MentionRelationshipToAuthor string      // edge from an actual associated author to an associated mention
	RelationshipClassVersion    string      // required for "family", empty otherwise
	DocumentType                string      // one selected type; mutually exclusive with DocumentTypes
	DocumentTypes               []string    // explicitly reviewed OR across letter/journal, maximum two
	Date                        *DateIntent // hard bounds must be applied in SQL before source limits
}

func (q StructuredCandidateQuery) validate() error {
	if q.AuthorID == uuid.Nil && q.AuthorRelationship == "" && q.MentionID == uuid.Nil &&
		q.MentionRelationshipToUser == "" && q.MentionRelationshipToAuthor == "" && q.DocumentType == "" && len(q.DocumentTypes) == 0 && q.Date == nil {
		return ErrInvalidCandidate
	}
	if (q.AuthorID == uuid.Nil) != (q.AuthorName == "") || (q.MentionID == uuid.Nil) != (q.MentionName == "") ||
		q.AuthorName != "" && !validText(q.AuthorName, 200) || q.MentionName != "" && !validText(q.MentionName, 200) {
		return ErrInvalidCandidate
	}
	if q.DocumentType != "" && q.DocumentType != "letter" && q.DocumentType != "journal" ||
		q.DocumentTypes != nil && (q.DocumentType != "" || len(q.DocumentTypes) == 0 || len(q.DocumentTypes) > 2) {
		return ErrInvalidCandidate
	}
	seenTypes := map[string]bool{}
	for _, kind := range q.DocumentTypes {
		if kind != "letter" && kind != "journal" || seenTypes[kind] {
			return ErrInvalidCandidate
		}
		seenTypes[kind] = true
	}
	classRequested := false
	for _, value := range []string{q.AuthorRelationship, q.MentionRelationshipToUser, q.MentionRelationshipToAuthor} {
		if value == "family" {
			classRequested = true
			continue
		}
		if value != "" {
			canonical, ok := persons.CanonicalRelationshipTerm(value)
			if !ok || canonical != value {
				return ErrInvalidCandidate
			}
		}
	}
	if classRequested != (q.RelationshipClassVersion == RelationshipClassVersion) ||
		q.RelationshipClassVersion != "" && q.RelationshipClassVersion != RelationshipClassVersion {
		return ErrInvalidCandidate
	}
	_, _, _, err := structuredHardDateBounds(q.Date)
	return err
}

func (q StructuredCandidateQuery) selectedDocumentTypes() []string {
	if q.DocumentType != "" {
		return []string{q.DocumentType}
	}
	return q.DocumentTypes
}

func candidateRelationshipOptions(value string) []string {
	if value == "family" {
		return append([]string(nil), familyRelationships...)
	}
	if value == "" {
		return []string{"spouse"}
	} // valid inert SQL placeholder
	return []string{value}
}

type StructuredCandidateStore interface {
	// Permission predicates precede independent SQL source limits and
	// preferred-document exclusion. No public API calls this yet.
	FindStructuredCandidates(context.Context, uuid.UUID, StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error)
}
