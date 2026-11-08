package discovery

import (
	"context"
	"reflect"

	"github.com/google/uuid"
)

// All selected author × named mention pairs must be read, never a truncated
// subset. This is a source-count bound, not a document cap or quality target.
const MaxAutomaticAuthorMentionPairs = 24

// A mentioned Person/relationship selection is one independent criterion.
// Separate permission-scoped source reads avoid cross-pairing an alias from
// one Person with another Person's directed relationship. Source caps remain
// per selection and the final metadata window is round-robin bounded.
func validateMentionAlternatives(q StructuredWindowRequest) error {
	if len(q.MentionAlternatives) == 0 && len(q.AuthorAlternatives) == 0 {
		if q.PairAuthorMentions {
			return ErrInvalidCandidate
		}
		return nil
	}
	if q.Metadata == nil || len(q.MentionAlternatives) > 11 || len(q.AuthorAlternatives) > 11 ||
		len(q.MentionAlternatives) > 0 && q.Metadata.MentionID == uuid.Nil && len(q.Metadata.mentionUserTerms()) == 0 && len(q.Metadata.mentionAuthorTerms()) == 0 ||
		len(q.AuthorAlternatives) > 0 && q.Metadata.AuthorID == uuid.Nil && len(q.Metadata.authorTerms()) == 0 {
		return ErrInvalidCandidate
	}
	authors := map[uuid.UUID]bool{q.Metadata.AuthorID: true}
	mentions := map[uuid.UUID][]StructuredCandidateQuery{}
	if q.Metadata.MentionID != uuid.Nil {
		mentions[q.Metadata.MentionID] = []StructuredCandidateQuery{*q.Metadata}
	}
	for _, alt := range q.AuthorAlternatives {
		if err := alt.validate(); err != nil {
			return err
		}
		if alt.AuthorID == uuid.Nil && len(alt.authorTerms()) == 0 || alt.AuthorID != uuid.Nil && authors[alt.AuthorID] ||
			alt.MentionID != q.Metadata.MentionID || alt.MentionName != q.Metadata.MentionName ||
			!reflect.DeepEqual(alt.mentionUserTerms(), q.Metadata.mentionUserTerms()) || !reflect.DeepEqual(alt.mentionAuthorTerms(), q.Metadata.mentionAuthorTerms()) ||
			alt.DocumentType != q.Metadata.DocumentType || !reflect.DeepEqual(alt.DocumentTypes, q.Metadata.DocumentTypes) || !reflect.DeepEqual(alt.Date, q.Metadata.Date) {
			return ErrInvalidCandidate
		}
		if alt.AuthorID != uuid.Nil {
			authors[alt.AuthorID] = true
		}
	}
	if q.PairAuthorMentions && (len(q.AuthorAlternatives) == 0 || len(q.MentionAlternatives) == 0 ||
		(len(q.AuthorAlternatives)+1)*(len(q.MentionAlternatives)+1) > MaxAutomaticAuthorMentionPairs ||
		q.Metadata.AuthorID == uuid.Nil || q.Metadata.MentionID == uuid.Nil ||
		q.Metadata.AuthorName == "" || q.Metadata.MentionName == "" ||
		len(q.Metadata.mentionAuthorTerms()) == 0 || len(q.Metadata.mentionUserTerms()) != 0) {
		return ErrInvalidCandidate
	}
	for _, alt := range q.MentionAlternatives {
		if err := alt.validate(); err != nil {
			return err
		}
		if q.PairAuthorMentions && (alt.MentionID == uuid.Nil || alt.MentionName != q.Metadata.MentionName ||
			!reflect.DeepEqual(alt.mentionAuthorTerms(), q.Metadata.mentionAuthorTerms()) || len(alt.mentionUserTerms()) != 0) ||
			alt.MentionID == uuid.Nil && len(alt.mentionUserTerms()) == 0 && len(alt.mentionAuthorTerms()) == 0 ||
			alt.AuthorID != q.Metadata.AuthorID || alt.AuthorName != q.Metadata.AuthorName ||
			!reflect.DeepEqual(alt.authorTerms(), q.Metadata.authorTerms()) ||
			alt.DocumentType != q.Metadata.DocumentType || !reflect.DeepEqual(alt.DocumentTypes, q.Metadata.DocumentTypes) ||
			!reflect.DeepEqual(alt.Date, q.Metadata.Date) {
			return ErrInvalidCandidate
		}
		if alt.MentionID != uuid.Nil {
			for _, earlier := range mentions[alt.MentionID] {
				if !q.AllowRepeatedMentionIdentity || sameMentionSelection(earlier, alt) {
					return ErrInvalidCandidate
				}
			}
			mentions[alt.MentionID] = append(mentions[alt.MentionID], alt)
		}
	}
	return nil
}

// Distinct anchored automatic clauses may refer to one Person via separate
// current names/private aliases or relationships. Exact duplicate selections
// still cannot inflate clause coverage; role preference counts distinct IDs.
func sameMentionSelection(a, b StructuredCandidateQuery) bool {
	return a.MentionID == b.MentionID && a.MentionName == b.MentionName &&
		reflect.DeepEqual(a.mentionUserTerms(), b.mentionUserTerms()) &&
		reflect.DeepEqual(a.mentionAuthorTerms(), b.mentionAuthorTerms())
}

func (s StructuredWindowStores) findMentionAlternatives(ctx context.Context, user uuid.UUID, q StructuredWindowRequest) (CandidateSelection[uuid.UUID], error) {
	sources := make([]CandidateSelection[uuid.UUID], 0, 1+len(q.AuthorAlternatives)+len(q.MentionAlternatives)+len(q.AuthorAlternatives)*len(q.MentionAlternatives))
	candidates := append([]StructuredCandidateQuery{*q.Metadata}, q.AuthorAlternatives...)
	candidates = append(candidates, q.MentionAlternatives...)
	if q.PairAuthorMentions {
		for _, author := range q.AuthorAlternatives {
			for _, mention := range q.MentionAlternatives {
				pair := author // retain this author's exact name and user relationship
				pair.MentionID, pair.MentionName = mention.MentionID, mention.MentionName
				pair.MentionRelationshipToAuthor = mention.MentionRelationshipToAuthor
				pair.MentionRelationshipsToAuthor = append([]string(nil), mention.MentionRelationshipsToAuthor...)
				pair.RelationshipClassVersion = mention.RelationshipClassVersion
				if err := pair.validate(); err != nil {
					return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
				}
				candidates = append(candidates, pair)
			}
		}
	}
	for _, candidate := range candidates {
		selected, err := s.Metadata.FindStructuredCandidates(ctx, user, candidate)
		if err != nil {
			return CandidateSelection[uuid.UUID]{}, err
		}
		if len(selected.Items) > MaxStructuredDocuments {
			return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
		}
		local := map[uuid.UUID]bool{}
		for _, id := range selected.Items {
			if id == uuid.Nil || local[id] {
				return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
			}
			local[id] = true
		}
		sources = append(sources, selected)
	}
	result := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}}
	seen := map[uuid.UUID]bool{}
	for _, source := range sources {
		result.CandidateLimited = result.CandidateLimited || source.CandidateLimited
	}
	for position := 0; position < MaxStructuredDocuments; position++ {
		for _, source := range sources {
			if position >= len(source.Items) {
				continue
			}
			id := source.Items[position]
			if seen[id] {
				continue
			}
			seen[id] = true
			if len(result.Items) == MaxStructuredDocuments {
				result.CandidateLimited = true
				continue
			}
			result.Items = append(result.Items, id)
		}
	}
	return result, nil
}

func (s StructuredWindowStores) recheckAllSelectedPersons(ctx context.Context, user uuid.UUID, q StructuredWindowRequest) error {
	if err := s.recheckSelectedPersons(ctx, user, q.Metadata); err != nil {
		return err
	}
	for i := range q.AuthorAlternatives {
		if err := s.recheckSelectedPersons(ctx, user, &q.AuthorAlternatives[i]); err != nil {
			return err
		}
	}
	for i := range q.MentionAlternatives {
		if err := s.recheckSelectedPersons(ctx, user, &q.MentionAlternatives[i]); err != nil {
			return err
		}
	}
	return nil
}
