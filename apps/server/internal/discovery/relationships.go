package discovery

import (
	"sort"
	"strings"

	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

const RelationshipNormalizationVersion = "relationship-normalization-v3"
const RelationshipClassVersion = "family-relationships-v1"

// "Relative" and "family member" intentionally mean the same broad family
// class. Keep it explicit and versioned: adding a new stored relationship must
// not silently change saved searches. Former partners and non-family social
// roles are excluded unless the user explicitly requests them.
var familyRelationships = func() []string {
	values := strings.Fields(`husband wife spouse partner fiance fiancee
		mother father parent stepmother stepfather stepparent foster_mother foster_father foster_parent adoptive_mother adoptive_father adoptive_parent
		son daughter child stepson stepdaughter stepchild foster_son foster_daughter foster_child adopted_son adopted_daughter adopted_child
		brother sister sibling stepbrother stepsister stepsibling half_brother half_sister half_sibling foster_brother foster_sister foster_sibling
		grandmother grandfather grandparent grandson granddaughter grandchild great_grandmother great_grandfather great_grandparent great_grandson great_granddaughter great_grandchild
		aunt uncle aunt_or_uncle niece nephew niece_or_nephew great_aunt great_uncle great_aunt_or_uncle great_niece great_nephew great_niece_or_nephew
		mother_in_law father_in_law parent_in_law son_in_law daughter_in_law child_in_law brother_in_law sister_in_law sibling_in_law guardian ward`)
	sort.Strings(values)
	return values
}()

type RelationshipTerm struct {
	Raw     string   `json:"raw"`
	Status  string   `json:"status"` // exact, class, proposed (unverified model intent), direction_conflict, unresolved
	Value   string   `json:"value,omitempty"`
	Options []string `json:"options,omitempty"`
}

type PersonRelationships struct {
	ToUser   []RelationshipTerm `json:"to_user"`
	ToAuthor []RelationshipTerm `json:"to_author"`
}

// NormalizeRelationship recognizes only supported persisted relationship values.
// Class expansions are broad, identical for "relative" and "family member",
// and never resolve a Person or prove that a relationship exists.
func NormalizeRelationship(raw, direction string) RelationshipTerm {
	result := RelationshipTerm{Raw: raw, Status: "unresolved"}
	term := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(term, "my ") {
		if direction != "to_user" {
			result.Status = "direction_conflict"
			return result
		}
		term = strings.TrimSpace(strings.TrimPrefix(term, "my "))
	} else if strings.HasPrefix(term, "author's ") {
		if direction != "to_author" {
			result.Status = "direction_conflict"
			return result
		}
		term = strings.TrimSpace(strings.TrimPrefix(term, "author's "))
	}
	switch term {
	case "relative", "relatives", "family", "family member", "family members":
		result.Status = "class"
		result.Value = "family"
		result.Options = append([]string(nil), familyRelationships...)
		return result
	}
	// Only explicit, versioned, unambiguous colloquial spellings may become
	// canonical values. A model proposal alone never establishes this mapping.
	if synonym, ok := map[string]string{
		"grandpa": "grandfather", "granddad": "grandfather", "grandad": "grandfather",
		"grandma": "grandmother", "grandmom": "grandmother", "grandmum": "grandmother", "granny": "grandmother",
	}[term]; ok {
		term = synonym
	}
	if value, ok := persons.CanonicalRelationshipTerm(term); ok {
		result.Status = "exact"
		result.Value = value
	}
	return result
}

func resolveRelationships(intent PersonIntent) PersonRelationships {
	result := PersonRelationships{ToUser: []RelationshipTerm{}, ToAuthor: []RelationshipTerm{}}
	for _, group := range []struct {
		phrases   []string
		mappings  []RelationshipMapping
		terms     *[]RelationshipTerm
		direction string
	}{
		{intent.RelationshipToUser, intent.RelationshipToUserMappings, &result.ToUser, "to_user"},
		{intent.RelationshipToAuthor, intent.RelationshipToAuthorMappings, &result.ToAuthor, "to_author"},
	} {
		for _, raw := range group.phrases {
			term := NormalizeRelationship(raw, group.direction)
			if term.Status == "unresolved" {
				for _, mapping := range group.mappings {
					if mapping.Raw == raw {
						term.Status, term.Value = "proposed", mapping.Value
						break
					}
				}
			}
			*group.terms = append(*group.terms, term)
		}
	}
	return result
}
