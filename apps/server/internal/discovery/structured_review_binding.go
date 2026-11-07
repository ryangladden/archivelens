package discovery

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrStructuredReviewIncomplete = errors.New("Discovery review requires further decisions")
var ErrStructuredCriterionUnsupported = errors.New("reviewed criterion has no structured retrieval representation")
var ErrStructuredIdentityChanged = errors.New("reviewed Person is no longer accessible")

// BindReviewedStructuredIntent is an INTERNAL, conservative handoff. Its input
// must first come from strict ParseAssemblyRequest, not a worker result or a
// persisted draft ID. It validates all eight explicit review decisions again,
// rechecks selected names/aliases, and refuses any active criterion that the
// current bounded structured lane cannot faithfully represent. It does NOT
// turn the Phase 1 preview's search_ready=false into a public search grant.
func BindReviewedStructuredIntent(ctx context.Context, user uuid.UUID, selector PersonSelector, input AssemblyRequest) (StructuredWindowRequest, error) {
	if user == uuid.Nil || selector == nil {
		return StructuredWindowRequest{}, ErrInvalidAssembly
	}
	if err := ValidateAssembly(input); err != nil {
		return StructuredWindowRequest{}, err
	}
	for _, decision := range input.Decisions {
		if decision.Status == "needs_review" {
			return StructuredWindowRequest{}, ErrStructuredReviewIncomplete
		}
	}
	var pendingRelative *ResolvedRelativeDate
	if input.Date != nil && input.Date.Phrase != "" {
		frozen, _ := time.Parse("2006-01-02", input.ReferenceDate) // validated above
		proposal, err := ResolveRelativeDate(input.Date.Phrase, frozen)
		if err != nil {
			return StructuredWindowRequest{}, ErrInvalidAssembly
		}
		pendingRelative = &proposal // display only, never applied as a filter
	}
	metadata := StructuredCandidateQuery{}
	if len(input.DocumentTypes) == 1 {
		metadata.DocumentType = input.DocumentTypes[0]
	} else if len(input.DocumentTypes) == 2 {
		metadata.DocumentTypes = append([]string(nil), input.DocumentTypes...)
	}
	if input.Date != nil && input.Date.Phrase == "" {
		before, after := input.Date.Before, input.Date.After
		interval := DateIntent{Hard: *input.Date.Hard}
		if before != "" {
			interval.Before = &before
		}
		if after != "" {
			interval.After = &after
		}
		metadata.Date = &interval
	}
	bindPerson := func(p ReviewedPerson, author bool) error {
		id := uuid.Nil
		if p.PersonID != "" {
			id, _ = uuid.Parse(p.PersonID) // strict ValidateAssembly above
			permitted, err := selector.CanSelect(ctx, user, p.Name, id)
			if err != nil {
				return err
			}
			if !permitted {
				return ErrStructuredIdentityChanged
			}
		}
		normalize := func(terms []string, direction string) ([]string, error) {
			result := []string{}
			seen := map[string]bool{}
			for _, raw := range terms {
				term := NormalizeRelationship(raw, direction)
				if term.Status != "exact" && term.Status != "class" {
					return nil, ErrInvalidAssembly
				}
				if term.Status == "class" {
					metadata.RelationshipClassVersion = RelationshipClassVersion
				}
				if !seen[term.Value] {
					result = append(result, term.Value)
					seen[term.Value] = true
				}
			}
			return result, nil
		}
		toUser, err := normalize(p.RelationshipToUser, "to_user")
		if err != nil {
			return err
		}
		toAuthor, err := normalize(p.RelationshipToAuthor, "to_author")
		if err != nil {
			return err
		}
		if author {
			metadata.AuthorID, metadata.AuthorName = id, p.Name
			if len(toUser) == 1 {
				metadata.AuthorRelationship = toUser[0]
			} else if len(toUser) > 1 {
				metadata.AuthorRelationships = toUser
			}
		} else {
			metadata.MentionID, metadata.MentionName = id, p.Name
			if len(toUser) == 1 {
				metadata.MentionRelationshipToUser = toUser[0]
			} else if len(toUser) > 1 {
				metadata.MentionRelationshipsToUser = toUser
			}
			if len(toAuthor) == 1 {
				metadata.MentionRelationshipToAuthor = toAuthor[0]
			} else if len(toAuthor) > 1 {
				metadata.MentionRelationshipsToAuthor = toAuthor
			}
		}
		return nil
	}
	if input.Author != nil {
		if err := bindPerson(*input.Author, true); err != nil {
			return StructuredWindowRequest{}, err
		}
	}
	if len(input.Mentioned) > 0 {
		if err := bindPerson(input.Mentioned[0], false); err != nil {
			return StructuredWindowRequest{}, err
		}
	}
	result := StructuredWindowRequest{UnservedSemantic: input.SemanticQuery, UnservedRelative: pendingRelative}
	for index, person := range input.Mentioned {
		if index == 0 {
			continue
		}
		first := metadata
		metadata.MentionID = uuid.Nil
		metadata.MentionName = ""
		metadata.MentionRelationshipToUser = ""
		metadata.MentionRelationshipsToUser = nil
		metadata.MentionRelationshipToAuthor = ""
		metadata.MentionRelationshipsToAuthor = nil
		if err := bindPerson(person, false); err != nil {
			return StructuredWindowRequest{}, err
		}
		metadata.RelationshipClassVersion = ""
		terms := append([]string(nil), metadata.authorTerms()...)
		terms = append(terms, metadata.mentionUserTerms()...)
		terms = append(terms, metadata.mentionAuthorTerms()...)
		for _, term := range terms {
			if term == "family" {
				metadata.RelationshipClassVersion = RelationshipClassVersion
			}
		}
		if err := metadata.validate(); err != nil {
			return StructuredWindowRequest{}, err
		}
		result.MentionAlternatives = append(result.MentionAlternatives, metadata)
		metadata = first
	}
	for _, person := range input.AuthorAlternatives {
		first := metadata
		metadata.AuthorID = uuid.Nil
		metadata.AuthorName = ""
		metadata.AuthorRelationship = ""
		metadata.AuthorRelationships = nil
		if err := bindPerson(person, true); err != nil {
			return StructuredWindowRequest{}, err
		}
		metadata.RelationshipClassVersion = ""
		terms := append([]string(nil), metadata.authorTerms()...)
		terms = append(terms, metadata.mentionUserTerms()...)
		terms = append(terms, metadata.mentionAuthorTerms()...)
		for _, term := range terms {
			if term == "family" {
				metadata.RelationshipClassVersion = RelationshipClassVersion
			}
		}
		if err := metadata.validate(); err != nil {
			return StructuredWindowRequest{}, err
		}
		result.AuthorAlternatives = append(result.AuthorAlternatives, metadata)
		metadata = first
	}
	if metadata.AuthorID != uuid.Nil || len(metadata.authorTerms()) > 0 || metadata.MentionID != uuid.Nil ||
		len(metadata.mentionUserTerms()) > 0 || len(metadata.mentionAuthorTerms()) > 0 || metadata.DocumentType != "" || len(metadata.DocumentTypes) > 0 || metadata.Date != nil {
		if err := metadata.validate(); err != nil {
			return StructuredWindowRequest{}, err
		}
		result.Metadata = &metadata
	}
	if len(input.Emotions)+len(input.Themes) > 0 {
		taxonomy := ClassificationCandidateQuery{Date: metadata.Date, Emotions: []string{}, Themes: []string{}}
		seenEmotions, seenThemes := map[string]bool{}, map[string]bool{}
		for _, item := range input.Emotions {
			taxonomy.Mappings = append(taxonomy.Mappings, StructuredTaxonomyMapping{Criterion: ScoreEmotion, RequestedTerm: item.RequestedTerm, Label: item.Label, Match: item.Match})
			if !seenEmotions[item.Label] {
				taxonomy.Emotions = append(taxonomy.Emotions, item.Label)
				seenEmotions[item.Label] = true
			}
		}
		for _, item := range input.Themes {
			taxonomy.Mappings = append(taxonomy.Mappings, StructuredTaxonomyMapping{Criterion: ScoreTheme, RequestedTerm: item.RequestedTerm, Label: item.Label, Match: item.Match})
			if !seenThemes[item.Label] {
				taxonomy.Themes = append(taxonomy.Themes, item.Label)
				seenThemes[item.Label] = true
			}
		}
		if err := taxonomy.validate(); err != nil {
			return StructuredWindowRequest{}, err
		}
		result.Taxonomy = &taxonomy
	}
	if err := validateUnservedStructuredIntent(result); err != nil {
		return StructuredWindowRequest{}, err
	}
	if result.Metadata == nil && result.Taxonomy == nil {
		if result.UnservedSemantic != "" || result.UnservedRelative != nil {
			return StructuredWindowRequest{}, ErrStructuredEvidenceUnavailable
		}
		return StructuredWindowRequest{}, ErrStructuredCriterionUnsupported
	}
	return result, nil
}
