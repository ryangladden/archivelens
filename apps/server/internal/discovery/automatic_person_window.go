package discovery

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// bindAutomaticRoles preserves independent OR alternatives within one author
// and up to twelve ordered mentioned clauses. One explicitly bound
// author-to-mention relation can use current document-specific evidence.
// Every permitted Person has a bounded source; no scope can be truncated.
func bindAutomaticRoles(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, store AutomaticPeopleStore, base StructuredWindowRequest) (StructuredWindowRequest, error) {
	if store == nil || plan.ScopeLimited || len(plan.People) == 0 || len(plan.People) > 13 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	mentions, authors, dependent := 0, 0, 0
	for index, criterion := range plan.People {
		switch criterion.Role {
		case "author":
			authors++
			if index != 0 || authors > 1 || criterion.Position != 0 {
				return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
			}
		case "mentioned":
			if criterion.Position != mentions {
				return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
			}
			mentions++
		default:
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if criterion.DocumentDependent {
			dependent++
		}
		if len(criterion.People) == 0 && !criterion.DocumentDependent || len(criterion.People) > 12 || mentions > 12 {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
	}
	if dependent > 0 {
		if dependent > 2 || mentions < 1 || mentions > 2 || plan.People[len(plan.People)-1].Role != "mentioned" {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if mentions == 2 {
			// Only a first unnamed author-relative clause followed by either
			// one independent mention or another unnamed author-relative clause.
			// Named dependent cross-products and selected authors remain unserved.
			if authors != 0 || !plan.People[0].DocumentDependent || len(plan.People[0].People) != 0 ||
				(plan.People[1].DocumentDependent && len(plan.People[1].People) != 0) ||
				(!plan.People[1].DocumentDependent && len(plan.People[1].People) == 0) {
				return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
			}
		} else if authors != 0 && len(plan.People[len(plan.People)-1].People) != 0 &&
			len(plan.People[0].People)*len(plan.People[len(plan.People)-1].People) > MaxAutomaticAuthorMentionPairs {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
	}
	mentionSlots := 0
	for _, criterion := range plan.People {
		if criterion.Role == "mentioned" {
			if criterion.DocumentDependent && len(criterion.People) == 0 {
				mentionSlots++
			} else {
				mentionSlots += len(criterion.People)
			}
		}
	}
	if mentionSlots > 12 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	seenMention := map[uuid.UUID]int{}
	for _, criterion := range plan.People {
		if criterion.Role != "mentioned" {
			continue
		}
		for _, person := range criterion.People {
			if earlier, ok := seenMention[person.ID]; ok && earlier != criterion.Position {
				base.AllowRepeatedMentionIdentity = true
			}
			seenMention[person.ID] = criterion.Position
		}
	}
	for _, criterion := range plan.People {
		var err error
		if criterion.DocumentDependent {
			base, err = bindAutomaticAuthorRelative(ctx, user, plan.Query, criterion, store, base)
		} else {
			base, err = bindOneAutomaticRole(ctx, user, plan.Query, criterion, store, base)
		}
		if err != nil {
			return StructuredWindowRequest{}, err
		}
	}
	if authors > 0 && mentions > 0 {
		// Author alternatives were created before the primary mention was bound.
		// Give each the SAME mention criterion rather than pairing an alias from
		// one Person with a different Person's relationship by accident.
		primary := base.Metadata
		for i := range base.AuthorAlternatives {
			alt := &base.AuthorAlternatives[i]
			alt.MentionID, alt.MentionName = primary.MentionID, primary.MentionName
			alt.MentionRelationshipToUser = primary.MentionRelationshipToUser
			alt.MentionRelationshipsToUser = append([]string(nil), primary.MentionRelationshipsToUser...)
			alt.MentionRelationshipToAuthor = primary.MentionRelationshipToAuthor
			alt.MentionRelationshipsToAuthor = append([]string(nil), primary.MentionRelationshipsToAuthor...)
			if primary.RelationshipClassVersion != "" {
				alt.RelationshipClassVersion = primary.RelationshipClassVersion
			}
			if err := alt.validate(); err != nil {
				return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
			}
		}
	}
	if dependent == 1 && authors == 1 && len(plan.People[1].People) > 0 &&
		len(plan.People[0].People) > 1 && len(plan.People[1].People) > 1 {
		base.PairAuthorMentions = true
	}
	if err := validateMentionAlternatives(base); err != nil {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	return base, nil
}

func bindOneAutomaticRole(ctx context.Context, user uuid.UUID, query string, criterion AutomaticPersonCriterion, store AutomaticPeopleStore, base StructuredWindowRequest) (StructuredWindowRequest, error) {
	if criterion.Role != "author" && criterion.Role != "mentioned" || criterion.Role == "author" && criterion.Position != 0 || criterion.Limited || criterion.NameLimited ||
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
	if criterion.NameStatus == "quoted" && (criterion.Name == "" || isSelfName(criterion.Name) || !roleNameQuoted(query, criterion.Name, criterion.Role)) ||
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
		if criterion.Role == "mentioned" {
			selected.MentionID, selected.MentionName = uuid.Nil, ""
			selected.MentionRelationshipToUser, selected.MentionRelationshipToAuthor = "", ""
			selected.MentionRelationshipsToUser, selected.MentionRelationshipsToAuthor = nil, nil
		}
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
		selected.RelationshipClassVersion = ""
		if slices.Contains(selected.authorTerms(), "family") || slices.Contains(selected.mentionUserTerms(), "family") {
			selected.RelationshipClassVersion = RelationshipClassVersion
		}
		if err := selected.validate(); err != nil {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if i == 0 && (criterion.Role == "author" || q.MentionID == uuid.Nil && len(q.mentionUserTerms()) == 0 && len(q.mentionAuthorTerms()) == 0) {
			base.Metadata = &selected
		} else if criterion.Role == "author" {
			base.AuthorAlternatives = append(base.AuthorAlternatives, selected)
		} else {
			base.MentionAlternatives = append(base.MentionAlternatives, selected)
		}
	}
	return base, nil
}

// An unnamed clause relies on the permitted actual author and mention in the
// same document. A named clause also binds every currently permitted exact
// name/private-alias match, never an inferred identity. An explicit adjacent
// apposition must tie the name to the relationship; independent phrases do not.
func bindAutomaticAuthorRelative(ctx context.Context, user uuid.UUID, query string, criterion AutomaticPersonCriterion, store AutomaticPeopleStore, base StructuredWindowRequest) (StructuredWindowRequest, error) {
	if criterion.Role != "mentioned" || criterion.Position > 1 || !criterion.DocumentDependent ||
		criterion.NameLimited || criterion.Limited || len(criterion.Relations) == 0 || len(criterion.Relations) > 8 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	named := criterion.NameStatus == "quoted"
	if named {
		if criterion.Name == "" || isSelfName(criterion.Name) || len(criterion.People) == 0 ||
			len(criterion.Relations) != 1 || !roleNameQuoted(query, criterion.Name, "mentioned") {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if err := recheckAutomaticNamedRelative(ctx, user, criterion, store); err != nil {
			return StructuredWindowRequest{}, err
		}
	} else if criterion.Name != "" || criterion.NameStatus != "absent" || len(criterion.NamePeople) != 0 || len(criterion.People) != 0 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	terms := []string{}
	for _, rel := range criterion.Relations {
		normalized := NormalizeRelationship(rel.Value, "to_author")
		if rel.Direction != "to_author" || rel.Status != normalized.Status ||
			(rel.Status != "exact" && rel.Status != "class") || normalized.Value != rel.Value ||
			len(rel.People) != 0 || rel.Limited ||
			(named && !mentionedNamedAuthorRelativeQuoted(query, criterion.Name, rel.Raw) ||
				!named && !mentionedAuthorRelativeQuoted(query, rel.Raw)) {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if !slices.Contains(terms, rel.Value) {
			terms = append(terms, rel.Value)
		}
	}
	selected := StructuredCandidateQuery{}
	if base.Metadata != nil {
		selected = *base.Metadata
	}
	if selected.MentionID != uuid.Nil || len(selected.mentionUserTerms()) != 0 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	if criterion.Position == 0 && len(selected.mentionAuthorTerms()) != 0 {
		return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
	}
	if criterion.Position == 1 {
		previous := selected.mentionAuthorTerms()
		duplicate := len(terms) == len(previous)
		for _, term := range terms {
			if !slices.Contains(previous, term) {
				duplicate = false
			}
		}
		if named || len(previous) == 0 || duplicate {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
	}
	if criterion.Position == 1 {
		selected.MentionRelationshipToAuthor = ""
		selected.MentionRelationshipsToAuthor = nil
	}
	if len(terms) == 1 {
		selected.MentionRelationshipToAuthor = terms[0]
	} else {
		selected.MentionRelationshipsToAuthor = terms
	}
	selected.RelationshipClassVersion = ""
	if slices.Contains(terms, "family") || slices.Contains(selected.authorTerms(), "family") {
		selected.RelationshipClassVersion = RelationshipClassVersion
	}
	if !named {
		if err := selected.validate(); err != nil {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if criterion.Position == 0 {
			base.Metadata = &selected
		} else {
			base.MentionAlternatives = append(base.MentionAlternatives, selected)
		}
		return base, nil
	}
	for i, person := range criterion.People {
		option := selected
		option.MentionID, option.MentionName = person.ID, criterion.Name
		if err := option.validate(); err != nil {
			return StructuredWindowRequest{}, ErrAutomaticCriteriaUnserved
		}
		if i == 0 {
			base.Metadata = &option
		} else {
			base.MentionAlternatives = append(base.MentionAlternatives, option)
		}
	}
	return base, nil
}

func mentionedAuthorRelativeQuoted(query, raw string) bool {
	term := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "author's ")
	if term == "" || !quotedNameInQuery(query, raw) {
		return false
	}
	pattern := `(?i)(?:^|[^\p{L}\p{N}])(?:mention|mentions|mentioning|named)\s+(?:the\s+)?author['’]s\s+` + regexp.QuoteMeta(term) + `(?:$|[^\p{L}\p{N}])`
	return regexp.MustCompile(pattern).MatchString(query)
}

// Only an adjacent apposition can bind a quoted name to this particular
// author-relative clause. “Mentioning Ada and the author's sister” describes
// two possible subjects, and must not silently assert an edge to Ada.
func mentionedNamedAuthorRelativeQuoted(query, name, raw string) bool {
	term := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "author's ")
	if term == "" || !quotedNameInQuery(query, raw) {
		return false
	}
	pattern := `(?i)(?:^|[^\p{L}\p{N}])(?:mention|mentions|mentioning|named)\s+` + regexp.QuoteMeta(name) + `(?:,\s*|\s+)(?:the\s+)?author['’]s\s+` + regexp.QuoteMeta(term) + `(?:$|[^\p{L}\p{N}])`
	return regexp.MustCompile(pattern).MatchString(query)
}

func recheckAutomaticNamedRelative(ctx context.Context, user uuid.UUID, criterion AutomaticPersonCriterion, store AutomaticPeopleStore) error {
	if store == nil {
		return ErrAutomaticCriteriaUnserved
	}
	fresh, err := store.ByName(ctx, user, criterion.Name)
	if err != nil {
		return err
	}
	if fresh.Limited || !slices.Equal(fresh.People, criterion.NamePeople) || !slices.Equal(fresh.People, criterion.People) {
		return ErrStructuredEvidenceChanged
	}
	return nil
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
