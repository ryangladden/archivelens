package discovery

import (
	"context"
	"reflect"
	"time"

	"github.com/google/uuid"
)

// AutomaticCriteriaPlan describes validated interpretation and CURRENT
// permission-scoped Person possibilities. It is NOT search evidence, a Person
// identity decision, a saved snapshot, or an HTTP authorization grant.
// Missing/limited/unsupported clauses cannot be silently omitted by a caller.
type AutomaticCriteriaPlan struct {
	Query              string
	ReferenceDate      string
	People             []AutomaticPersonCriterion
	SelfAuthorProposal *ScopedPerson // rechecked explicit designation, review-only; never a search criterion
	DocumentTypes      []string
	Emotions           []AutomaticTaxonomyCriterion
	Themes             []AutomaticTaxonomyCriterion
	Date               *DateIntent
	SemanticQuery      string
	Unserved           []string // stable codes; no public route may claim these were searched
	ScopeLimited       bool
}

type AutomaticTaxonomyCriterion struct {
	RequestedTerm string
	Label         string
	Match         string // exact or adjacent; never a document-level check mark
}

type AutomaticRelationCriterion struct {
	Raw       string
	Direction string // to_user or to_author
	Value     string
	Status    string         // exact, class, proposed, unresolved, direction_conflict
	People    []ScopedPerson // only for exact/class to_user; checked currently, not document associations
	Limited   bool
}

type AutomaticPersonCriterion struct {
	Role              string // author or mentioned
	Position          int
	Name              string
	NameStatus        string // quoted, unanchored, absent
	NamePeople        []ScopedPerson
	NameLimited       bool
	Relations         []AutomaticRelationCriterion
	People            []ScopedPerson // union within alternatives, intersection with a quoted name
	Limited           bool
	DocumentDependent bool // a to_author relationship needs an associated author in each document
}

// PlanAutomaticCriteria makes a NEW interpretation and then expands only
// anchored, validated names/relationships. It does not use the preview's
// PersonMatch IDs (which may have changed), nor allow the worker to supply
// Person candidates, private aliases or edges. It cannot run retrieval.
func (s Service) PlanAutomaticCriteria(ctx context.Context, user uuid.UUID, query string, store AutomaticPeopleStore) (AutomaticCriteriaPlan, error) {
	if store == nil || user == uuid.Nil {
		return AutomaticCriteriaPlan{}, ErrInvalidAutomaticPeople
	}
	preview, err := s.Interpret(ctx, user, query)
	if err != nil {
		return AutomaticCriteriaPlan{}, err
	}
	if preview.CriterionCoverage != "unverified" || preview.SearchReady ||
		Validate(preview.WorkerResult) != nil || preview.ReferenceDate == "" {
		return AutomaticCriteriaPlan{}, ErrInvalidInterpretation
	}
	plan := AutomaticCriteriaPlan{Query: query, ReferenceDate: preview.ReferenceDate,
		People: []AutomaticPersonCriterion{}, DocumentTypes: append([]string(nil), preview.Interpretation.DocumentTypes...),
		Emotions: []AutomaticTaxonomyCriterion{}, Themes: []AutomaticTaxonomyCriterion{},
		SemanticQuery: preview.Interpretation.SemanticQuery, Unserved: []string{}}
	if preview.Interpretation.Date != nil {
		date := *preview.Interpretation.Date
		if date.Before != nil {
			before := *date.Before
			date.Before = &before
		}
		if date.After != nil {
			after := *date.After
			date.After = &after
		}
		plan.Date = &date
	}
	for _, item := range preview.Interpretation.Emotions {
		plan.Emotions = append(plan.Emotions, AutomaticTaxonomyCriterion{item.RequestedTerm, item.Label, item.Match})
	}
	for _, item := range preview.Interpretation.Themes {
		plan.Themes = append(plan.Themes, AutomaticTaxonomyCriterion{item.RequestedTerm, item.Label, item.Match})
	}
	if len(preview.Interpretation.UnsupportedMediumPhrases) > 0 {
		plan.Unserved = append(plan.Unserved, "unsupported_medium")
	}
	dateNeedsClarification := false
	for _, clarification := range preview.Clarifications {
		if clarification.Code == "date_requires_clarification" {
			dateNeedsClarification = true
		}
	}
	if len(preview.Interpretation.UnresolvedTimePhrases) > 0 ||
		preview.Interpretation.Date == nil && dateNeedsClarification {
		plan.Unserved = append(plan.Unserved, "unresolved_date")
	}
	selfIntent := preview.Interpretation.SelfAuthorshipPhrase != nil
	if author := preview.Interpretation.Author; author != nil {
		if author.Name != nil && isSelfName(*author.Name) {
			selfIntent = true
		}
		for _, term := range author.RelationshipToUser {
			if isSelfRelation(term) {
				selfIntent = true
			}
		}
	}
	if selfIntent {
		if preview.AuthorMatch != nil && preview.AuthorMatch.Status == "resolved" && preview.AuthorMatch.PersonID != nil {
			// Interpretation offers self only for an unambiguous authorship cue.
			// Reread the explicit designation and Person permission before the
			// diagnostic can show private identity; it is NOT a search selection.
			resolver, ok := s.Persons.(interface {
				SelfPerson(context.Context, uuid.UUID) (*PersonMatch, error)
			})
			if !ok {
				return AutomaticCriteriaPlan{}, ErrStructuredEvidenceChanged
			}
			current, err := resolver.SelfPerson(ctx, user)
			if err != nil {
				return AutomaticCriteriaPlan{}, err
			}
			if current == nil || current.Status != "resolved" || current.PersonID == nil ||
				*current.PersonID != *preview.AuthorMatch.PersonID || current.Name != preview.AuthorMatch.Name {
				return AutomaticCriteriaPlan{}, ErrStructuredEvidenceChanged
			}
			plan.SelfAuthorProposal = &ScopedPerson{ID: *current.PersonID, Name: current.Name, MatchedBy: "self_designation"}
			plan.Unserved = appendUniqueCode(plan.Unserved, "self_authorship_requires_confirmation")
		} else {
			plan.Unserved = appendUniqueCode(plan.Unserved, "self_authorship_requires_identity")
		}
	}
	if plan.SemanticQuery != "" {
		plan.Unserved = append(plan.Unserved, "semantic_lane_unavailable")
	}
	for _, clarification := range preview.Clarifications {
		if clarification.Code == "unresolved_relationship" || clarification.Code == "direction_conflict" || clarification.Code == "unanchored_document_type" || clarification.Code == "unanchored_taxonomy_term" || clarification.Code == "hard_date_requires_confirmation" {
			plan.Unserved = appendUniqueCode(plan.Unserved, clarification.Code)
		}
	}
	add := func(person PersonIntent, relations PersonRelationships, role string, position int) error {
		criterion := AutomaticPersonCriterion{Role: role, Position: position, NameStatus: "absent", Relations: []AutomaticRelationCriterion{}, NamePeople: []ScopedPerson{}, People: []ScopedPerson{}}
		var nameScope ScopedPeople
		if person.Name != nil {
			criterion.Name = *person.Name
			criterion.NameStatus = "unanchored"
			if roleNameQuoted(query, *person.Name, role) && !isSelfName(*person.Name) {
				criterion.NameStatus = "quoted"
				var err error
				nameScope, err = store.ByName(ctx, user, *person.Name)
				if err != nil {
					return err
				}
				criterion.NamePeople = append([]ScopedPerson(nil), nameScope.People...)
				criterion.NameLimited = nameScope.Limited
				criterion.Limited = nameScope.Limited
			} else {
				plan.Unserved = appendUniqueCode(plan.Unserved, "unanchored_person_name")
			}
		}
		byRelationship := map[uuid.UUID]ScopedPerson{}
		hasUserRelation := false
		for _, group := range []struct {
			terms     []RelationshipTerm
			direction string
		}{
			{relations.ToUser, "to_user"}, {relations.ToAuthor, "to_author"},
		} {
			for _, term := range group.terms {
				item := AutomaticRelationCriterion{Raw: term.Raw, Direction: group.direction, Value: term.Value, Status: term.Status, People: []ScopedPerson{}}
				if group.direction == "to_author" && (term.Status == "exact" || term.Status == "class") {
					criterion.DocumentDependent = true
				}
				if group.direction == "to_user" && (term.Status == "exact" || term.Status == "class") {
					hasUserRelation = true
					matched, err := store.ByUserRelationship(ctx, user, term.Value)
					if err != nil {
						return err
					}
					item.People = append([]ScopedPerson(nil), matched.People...)
					item.Limited = matched.Limited
					criterion.Limited = criterion.Limited || matched.Limited
					for _, p := range matched.People {
						byRelationship[p.ID] = p
					}
				} else if term.Status == "proposed" || term.Status == "unresolved" || term.Status == "direction_conflict" {
					plan.Unserved = appendUniqueCode(plan.Unserved, "unresolved_relationship")
				}
				criterion.Relations = append(criterion.Relations, item)
			}
		}
		if criterion.NameStatus == "quoted" {
			for _, p := range criterion.NamePeople {
				if hasUserRelation {
					if _, ok := byRelationship[p.ID]; !ok {
						continue
					}
				}
				criterion.People = append(criterion.People, p)
			}
		} else if criterion.NameStatus == "absent" && hasUserRelation {
			// Stable order across multiple OR relationship phrases.
			for _, group := range criterion.Relations {
				for _, p := range group.People {
					found := false
					for _, existing := range criterion.People {
						if existing.ID == p.ID {
							found = true
							break
						}
					}
					if !found {
						criterion.People = append(criterion.People, p)
					}
				}
			}
		}
		if criterion.Limited {
			plan.ScopeLimited = true
			plan.Unserved = appendUniqueCode(plan.Unserved, "person_scope_limited")
		}
		plan.People = append(plan.People, criterion)
		return nil
	}
	if preview.Interpretation.Author != nil && !(plan.SelfAuthorProposal != nil && selfOnlyAuthorIntent(*preview.Interpretation.Author)) {
		if preview.AuthorRelationships == nil {
			return AutomaticCriteriaPlan{}, ErrInvalidInterpretation
		}
		if err := add(*preview.Interpretation.Author, *preview.AuthorRelationships, "author", 0); err != nil {
			return AutomaticCriteriaPlan{}, err
		}
	}
	if len(preview.Interpretation.Mentioned) != len(preview.MentionRelationships) {
		return AutomaticCriteriaPlan{}, ErrInvalidInterpretation
	}
	for i, person := range preview.Interpretation.Mentioned {
		if err := add(person, preview.MentionRelationships[i], "mentioned", i); err != nil {
			return AutomaticCriteriaPlan{}, err
		}
	}
	// Refuse observed changes in private aliases, direct labels, permitted
	// self edges, or Person permissions across these separately bounded reads.
	// This is NOT an atomic HTTP response-time grant; the future response/cursor
	// path must reauthorize again before returning private fields.
	for _, criterion := range plan.People {
		if criterion.NameStatus == "quoted" {
			fresh, err := store.ByName(ctx, user, criterion.Name)
			if err != nil {
				return AutomaticCriteriaPlan{}, err
			}
			if fresh.Limited != criterion.NameLimited || !reflect.DeepEqual(fresh.People, criterion.NamePeople) {
				return AutomaticCriteriaPlan{}, ErrStructuredEvidenceChanged
			}
		}
		for _, relation := range criterion.Relations {
			if relation.Direction != "to_user" || relation.Status != "exact" && relation.Status != "class" {
				continue
			}
			fresh, err := store.ByUserRelationship(ctx, user, relation.Value)
			if err != nil {
				return AutomaticCriteriaPlan{}, err
			}
			if fresh.Limited != relation.Limited || !reflect.DeepEqual(fresh.People, relation.People) {
				return AutomaticCriteriaPlan{}, ErrStructuredEvidenceChanged
			}
		}
	}
	// A frozen UTC date is part of the diagnostic even though this does not
	// establish a result-time authorization or the future five-year fallback.
	if _, err := time.Parse("2006-01-02", plan.ReferenceDate); err != nil {
		return AutomaticCriteriaPlan{}, ErrInvalidInterpretation
	}
	return plan, nil
}

// Self is an explicit user-owned proposal, never a relationship or an
// automatically selected author. Keep any other proposed author intent visible.
func selfOnlyAuthorIntent(author PersonIntent) bool {
	if author.Name != nil && !isSelfName(*author.Name) ||
		len(author.RelationshipToAuthor) > 0 || len(author.RelationshipToAuthorMappings) > 0 {
		return false
	}
	for _, term := range author.RelationshipToUser {
		if !isSelfRelation(term) {
			return false
		}
	}
	for _, mapping := range author.RelationshipToUserMappings {
		if !isSelfRelation(mapping.Raw) {
			return false
		}
	}
	return author.Name != nil || len(author.RelationshipToUser) > 0
}

func appendUniqueCode(codes []string, value string) []string {
	for _, code := range codes {
		if code == value {
			return codes
		}
	}
	return append(codes, value)
}
