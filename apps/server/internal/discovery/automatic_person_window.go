package discovery

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// bindAutomaticSingleRole is intentionally narrower than full automatic Person
// search. Every selected Person is one independent source; the structured
// reader supports at most twelve OR alternatives per role. Never truncate a
// larger permission scope or drop a second requested role to fit that bound.
func bindAutomaticSingleRole(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, store AutomaticPeopleStore, base StructuredWindowRequest) (StructuredWindowRequest, error) {
	if store == nil || len(plan.People) != 1 || plan.ScopeLimited {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	criterion := plan.People[0]
	if criterion.Role != "author" && criterion.Role != "mentioned" || criterion.Position != 0 || criterion.Limited || criterion.NameLimited ||
		criterion.DocumentDependent || len(criterion.People) == 0 || len(criterion.People) > 12 || len(criterion.Relations) > 8 ||
		criterion.NameStatus != "absent" && criterion.NameStatus != "quoted" ||
		criterion.NameStatus == "absent" && (criterion.Name != "" || len(criterion.NamePeople) > 0) {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	terms := []string{}
	for _, relation := range criterion.Relations {
		normalized := NormalizeRelationship(relation.Value, "to_user")
		if relation.Direction != "to_user" || relation.Status != "exact" && relation.Status != "class" ||
			normalized.Value != relation.Value || normalized.Status != relation.Status ||
			!slices.Contains(terms, relation.Value) && len(terms) == 8 {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if !slices.Contains(terms, relation.Value) {
			terms = append(terms, relation.Value)
		}
	}
	if criterion.NameStatus == "quoted" && (criterion.Name == "" || isSelfName(criterion.Name) || !roleNameQuoted(plan.Query, criterion.Name, criterion.Role)) ||
		criterion.NameStatus == "absent" && len(terms) == 0 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	if err := recheckAutomaticSingleRole(ctx, user, criterion, store); err != nil {
		return StructuredWindowRequest{}, err
	}
	q := StructuredCandidateQuery{}
	if base.Metadata != nil {
		q = *base.Metadata
	}
	for i, person := range criterion.People {
		selected := q
		name := person.Name
		if criterion.NameStatus == "quoted" {
			name = criterion.Name // preserves the exact private alias, if selected
		}
		if criterion.Role == "author" {
			selected.AuthorID, selected.AuthorName = person.ID, name
			if len(terms) == 1 {
				selected.AuthorRelationship = terms[0]
			} else if len(terms) > 1 {
				selected.AuthorRelationships = append([]string(nil), terms...)
			}
		} else {
			selected.MentionID, selected.MentionName = person.ID, name
			if len(terms) == 1 {
				selected.MentionRelationshipToUser = terms[0]
			} else if len(terms) > 1 {
				selected.MentionRelationshipsToUser = append([]string(nil), terms...)
			}
		}
		if slices.Contains(terms, "family") {
			selected.RelationshipClassVersion = RelationshipClassVersion
		}
		if err := selected.validate(); err != nil {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if i == 0 {
			base.Metadata = &selected
		} else if criterion.Role == "author" {
			base.AuthorAlternatives = append(base.AuthorAlternatives, selected)
		} else {
			base.MentionAlternatives = append(base.MentionAlternatives, selected)
		}
	}
	if err := validateMentionAlternatives(base); err != nil {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	return base, nil
}

// Reread the entire current permission scope before AND after the bounded
// retrieval. This detects observed alias/relationship/permission changes but
// is not an atomic response-time authorization grant.
func recheckAutomaticSingleRole(ctx context.Context, user uuid.UUID, criterion AutomaticPersonCriterion, store AutomaticPeopleStore) error {
	if store == nil {
		return ErrAutomaticCriteriaUnserved
	}
	var names []ScopedPerson
	if criterion.NameStatus == "quoted" {
		fresh, err := store.ByName(ctx, user, criterion.Name)
		if err != nil {
			return err
		}
		if fresh.Limited || !slices.Equal(fresh.People, criterion.NamePeople) {
			return ErrStructuredEvidenceChanged
		}
		names = fresh.People
	}
	byRelation := map[uuid.UUID]ScopedPerson{}
	for _, relation := range criterion.Relations {
		fresh, err := store.ByUserRelationship(ctx, user, relation.Value)
		if err != nil {
			return err
		}
		if fresh.Limited || !slices.Equal(fresh.People, relation.People) {
			return ErrStructuredEvidenceChanged
		}
		for _, person := range fresh.People {
			byRelation[person.ID] = person
		}
	}
	actual := []ScopedPerson{}
	if criterion.NameStatus == "quoted" {
		for _, person := range names {
			if len(criterion.Relations) == 0 {
				actual = append(actual, person)
			} else if _, ok := byRelation[person.ID]; ok {
				actual = append(actual, person)
			}
		}
	} else {
		for _, relation := range criterion.Relations {
			for _, person := range relation.People {
				if !slices.ContainsFunc(actual, func(existing ScopedPerson) bool { return existing.ID == person.ID }) {
					actual = append(actual, person)
				}
			}
		}
	}
	if !slices.Equal(actual, criterion.People) {
		return ErrStructuredEvidenceChanged
	}
	return nil
}
