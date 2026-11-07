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
	AuthorID                     uuid.UUID
	AuthorName                   string   // selected canonical name or current private alias, required with ID
	AuthorRelationship           string   // exact stored term or versioned family class, to user
	AuthorRelationships          []string // explicitly selected alternatives, mutually exclusive with singular term
	MentionID                    uuid.UUID
	MentionName                  string // selected canonical name or current private alias, required with ID
	MentionRelationshipToUser    string
	MentionRelationshipsToUser   []string    // alternatives to user, never author-directed edges
	MentionRelationshipToAuthor  string      // edge from an actual associated author to an associated mention
	MentionRelationshipsToAuthor []string    // alternatives from an associated author
	RelationshipClassVersion     string      // required for "family", empty otherwise
	DocumentType                 string      // one selected type; mutually exclusive with DocumentTypes
	DocumentTypes                []string    // explicitly reviewed OR across letter/journal, maximum two
	Date                         *DateIntent // hard bounds must be applied in SQL before source limits
}

func (q StructuredCandidateQuery) validate() error {
	if q.AuthorID == uuid.Nil && len(q.authorTerms()) == 0 && q.MentionID == uuid.Nil &&
		len(q.mentionUserTerms()) == 0 && len(q.mentionAuthorTerms()) == 0 && q.DocumentType == "" && len(q.DocumentTypes) == 0 && q.Date == nil {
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
	for _, group := range []struct {
		singular string
		plural   []string
	}{
		{q.AuthorRelationship, q.AuthorRelationships},
		{q.MentionRelationshipToUser, q.MentionRelationshipsToUser},
		{q.MentionRelationshipToAuthor, q.MentionRelationshipsToAuthor},
	} {
		if group.plural != nil && (group.singular != "" || len(group.plural) == 0 || len(group.plural) > 8) {
			return ErrInvalidCandidate
		}
		seen := map[string]bool{}
		values := group.plural
		if group.singular != "" {
			values = []string{group.singular}
		}
		for _, value := range values {
			if value == "family" {
				classRequested = true
			} else {
				canonical, ok := persons.CanonicalRelationshipTerm(value)
				if !ok || canonical != value {
					return ErrInvalidCandidate
				}
			}
			if seen[value] {
				return ErrInvalidCandidate
			}
			seen[value] = true
		}
	}
	if classRequested != (q.RelationshipClassVersion == RelationshipClassVersion) ||
		q.RelationshipClassVersion != "" && q.RelationshipClassVersion != RelationshipClassVersion {
		return ErrInvalidCandidate
	}
	_, _, _, err := structuredHardDateBounds(q.Date)
	return err
}

func relationshipTerms(singular string, plural []string) []string {
	if singular != "" {
		return []string{singular}
	}
	return plural
}
func (q StructuredCandidateQuery) authorTerms() []string {
	return relationshipTerms(q.AuthorRelationship, q.AuthorRelationships)
}
func (q StructuredCandidateQuery) mentionUserTerms() []string {
	return relationshipTerms(q.MentionRelationshipToUser, q.MentionRelationshipsToUser)
}
func (q StructuredCandidateQuery) mentionAuthorTerms() []string {
	return relationshipTerms(q.MentionRelationshipToAuthor, q.MentionRelationshipsToAuthor)
}

func (q StructuredCandidateQuery) selectedDocumentTypes() []string {
	if q.DocumentType != "" {
		return []string{q.DocumentType}
	}
	return q.DocumentTypes
}

func candidateRelationshipOptions(value string) []string {
	return candidateRelationshipOptionsFor(relationshipTerms(value, nil))
}

func candidateRelationshipOptionsFor(values []string) []string {
	if len(values) == 0 {
		return []string{"spouse"}
	} // inert placeholder for guarded SQL
	result := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		options := []string{value}
		if value == "family" {
			options = familyRelationships
		}
		for _, option := range options {
			if !seen[option] {
				result = append(result, option)
				seen[option] = true
			}
		}
	}
	return result
}

type StructuredCandidateStore interface {
	// Permission predicates precede independent SQL source limits and
	// preferred-document exclusion. No public API calls this yet.
	FindStructuredCandidates(context.Context, uuid.UUID, StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error)
}
