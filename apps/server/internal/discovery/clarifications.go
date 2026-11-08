package discovery

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clarification codes are Go-owned safety cues, not model-provided filters.
// A future search service must re-evaluate them against the original query and
// edited intent before retrieval; a preview status alone is not an access grant.
type Clarification struct {
	Code string `json:"code"`
}

func orderedClarifications(seen map[string]bool) []Clarification {
	result := []Clarification{}
	for _, code := range []string{
		"unsupported_medium", "unresolved_time_requires_review", "date_requires_clarification", "hard_date_requires_confirmation", "self_identity_unavailable",
		"unanchored_document_type", "unanchored_taxonomy_term", "taxonomy_mapping_requires_review",
		"ambiguous_person", "unresolved_person", "unresolved_relationship", "direction_conflict",
	} {
		if seen[code] {
			result = append(result, Clarification{Code: code})
		}
	}
	return result
}

func quotedNameInQuery(query, name string) bool {
	query, name = strings.ToLower(query), strings.ToLower(name)
	for start := 0; start < len(query); {
		index := strings.Index(query[start:], name)
		if index < 0 {
			return false
		}
		index += start
		end := index + len(name)
		beforeOK, afterOK := index == 0, end == len(query)
		if index > 0 {
			before, _ := utf8.DecodeLastRuneInString(query[:index])
			beforeOK = !unicode.IsLetter(before) && !unicode.IsNumber(before)
		}
		if end < len(query) {
			after, _ := utf8.DecodeRuneInString(query[end:])
			afterOK = !unicode.IsLetter(after) && !unicode.IsNumber(after)
		}
		if beforeOK && afterOK {
			return true
		}
		start = index + 1
	}
	return false
}

// Models may propose supported labels but cannot invent a relationship or
// class not actually present in the user's query. Resolve only exact quotes;
// colloquial normalization requires an explicitly versioned rule later.
func anchorRelationships(relationships *PersonRelationships, query string) {
	for _, group := range []struct {
		terms     *[]RelationshipTerm
		direction string
	}{
		{&relationships.ToUser, "to_user"}, {&relationships.ToAuthor, "to_author"},
	} {
		for index := range *group.terms {
			term := &(*group.terms)[index]
			if !quotedNameInQuery(query, term.Raw) || !relationshipDirectionQuoted(query, term.Raw, group.direction) {
				term.Status = "unresolved"
				term.Value = ""
				term.Options = nil
			}
		}
	}
}

func relationshipDirectionQuoted(query, raw, direction string) bool {
	term := strings.ToLower(strings.TrimSpace(raw))
	if direction == "to_user" {
		term = strings.TrimPrefix(term, "my ")
		if quotedNameInQuery(query, "my "+term) {
			return true
		}
		// The broad family class has an explicitly supported author cue.
		if term == "relative" || term == "family member" {
			return quotedNameInQuery(query, "from a "+term) || quotedNameInQuery(query, "by a "+term)
		}
		return false
	}
	term = strings.TrimPrefix(term, "author's ")
	return quotedNameInQuery(query, "author's "+term) || quotedNameInQuery(query, "the author's "+term)
}

// A quoted relationship cannot assign a Person role on its own. Keep these
// cues deliberately narrower than the general relationship direction check:
// “mentioning my wife” is not evidence that she authored a document.
func roleRelationshipQuoted(query, raw, role string) bool {
	term := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(raw), "my ")))
	if term == "" || !quotedNameInQuery(query, "my "+term) {
		return false
	}
	cue := "mentioning|mentions|mention|named"
	if role == "author" {
		cue = "by|from"
	}
	return regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` + cue + `)\s+my\s+` + regexp.QuoteMeta(term) + `(?:$|[^\p{L}\p{N}])`).MatchString(query)
}

// Only explicit role cues may authorize a Person lookup.
func roleNameQuoted(query, name, role string) bool {
	cue := "mentioning|mentions|mention|named"
	if role == "author" {
		cue = "by|from"
	}
	namePattern := regexp.QuoteMeta(name)
	boundary := `(?:$|[^\p{L}\p{N}])`
	pattern := `(?i)(?:^|[^\p{L}\p{N}])(?:` + cue + `)\s+` + namePattern + boundary
	if regexp.MustCompile(pattern).MatchString(query) {
		return true
	}
	// A possessive may express authorship, but never a mention role.
	if role == "author" {
		return regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])` + namePattern + `['’]s\s+(?:letter|letters|journal|journals)` + boundary).MatchString(query)
	}
	return false
}

var explicitDateClause = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:(before|earlier than|prior to)|(after|later than))\s+(\d{4}(?:-\d{2}-\d{2})?)`)

// A model must not omit a stated date bound, even if the bounds it retained
// are individually quoted. A calendar parser for inferred ranges comes later.
func dateBoundsCoverQuery(query string, intent *DateIntent) bool {
	for _, indices := range explicitDateClause.FindAllStringSubmatchIndex(query, -1) {
		end := indices[7] // third capture is the numeric date bound
		if end < len(query) {
			next, _ := utf8.DecodeRuneInString(query[end:])
			if unicode.IsLetter(next) || unicode.IsNumber(next) || next == '/' || next == '-' {
				continue // part of a longer word/date; not an explicit bound
			}
		}
		bound := query[indices[6]:indices[7]]
		if indices[2] != -1 {
			if intent == nil || intent.Before == nil || *intent.Before != bound {
				return false
			}
		} else if intent == nil || intent.After == nil || *intent.After != bound {
			return false
		}
	}
	return true
}

func dateDirectionQuoted(query, bound, direction string) bool {
	cue := "before|earlier than|prior to"
	if direction == "after" {
		cue = "after|later than"
	}
	// Require the same literal bound and direction in one phrase. A year in
	// a full date or decade cannot authorize a broader year-only filter.
	pattern := `(?i)(?:^|[^\p{L}\p{N}])(?:` + cue + `)\s+` + regexp.QuoteMeta(bound) + `(?:$|[^\p{L}\p{N}/-])`
	return regexp.MustCompile(pattern).MatchString(query)
}

func dateBoundsQuoted(query string, intent *DateIntent) bool {
	if intent == nil {
		return true
	}
	if intent.After != nil && !dateDirectionQuoted(query, *intent.After, "after") {
		return false
	}
	if intent.Before != nil && !dateDirectionQuoted(query, *intent.Before, "before") {
		return false
	}
	return true
}

const TaxonomyMappingVersion = "discovery-taxonomy-mapping-v3"

// Only explicitly reviewed identity/synonym mappings may stay exact. The
// worker's unsupported exact mappings become adjacent suggestions, never ✓.
func approvedExactMapping(term TaxonomyIntent) bool {
	if strings.EqualFold(term.RequestedTerm, term.Label) {
		return true
	}
	return strings.EqualFold(term.RequestedTerm, "politics") && term.Label == "political_civic_life" ||
		strings.EqualFold(term.RequestedTerm, "moving") && term.Label == "moving_relocation" ||
		term.Label == "bereavement" && explicitBereavementPhrase.MatchString(term.RequestedTerm)
}

var explicitBereavementPhrase = regexp.MustCompile(`(?i)\bloved one[’']s passing\b`)

// Drop worker-only criteria rather than presenting guessed filters as approved.
func anchorRequestedCriteria(intent *Interpretation, query string) (bool, bool, bool) {
	droppedType, droppedTaxonomy, downgradedMapping := false, false, false
	types := make([]string, 0, len(intent.DocumentTypes))
	for _, kind := range intent.DocumentTypes {
		if quotedNameInQuery(query, kind) || quotedNameInQuery(query, kind+"s") {
			types = append(types, kind)
		} else {
			droppedType = true
		}
	}
	intent.DocumentTypes = types
	filter := func(items []TaxonomyIntent) []TaxonomyIntent {
		grounded := make([]TaxonomyIntent, 0, len(items))
		for _, item := range items {
			if quotedNameInQuery(query, item.RequestedTerm) {
				if item.Match == "exact" && !approvedExactMapping(item) {
					item.Match = "adjacent"
					downgradedMapping = true
				}
				grounded = append(grounded, item)
			} else {
				droppedTaxonomy = true
			}
		}
		return grounded
	}
	intent.Emotions = filter(intent.Emotions)
	intent.Themes = filter(intent.Themes)
	return droppedType, droppedTaxonomy, downgradedMapping
}

func explicitHardDateCue(query string, intent *DateIntent) bool {
	if intent == nil {
		return false
	}
	seen := false
	for _, term := range []struct {
		bound     *string
		direction string
	}{{intent.Before, "before"}, {intent.After, "after"}} {
		if term.bound == nil {
			continue
		}
		// "Only letters before 1970" is supported; "only letters,
		// before 1970" is ambiguous and must not silently become hard.
		pattern := `(?i)(?:^|[^\p{L}\p{N}])(?:only|strictly|exclusively)\s+(?:(?:letters?|journals?)\s+)?` +
			term.direction + `\s+` + regexp.QuoteMeta(*term.bound) + `(?:$|[^\p{L}\p{N}/-])`
		// Hard applies to the WHOLE interval. A cue on just one of two
		// bounds cannot exclude on the other bound without confirmation.
		if !regexp.MustCompile(pattern).MatchString(query) {
			return false
		}
		seen = true
	}
	return seen
}

// A worker-quoted self phrase is not enough to decide an author role. Only
// conservative, Go-owned first-person authorship cues can offer the user's
// explicit self Person as a review candidate, never a search filter.
var selfAuthorshipCue = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:i\s+(?:wrote|authored)|(?:written|authored)\s+by\s+me|(?:by|from)\s+(?:me|myself))(?:$|[^\p{L}\p{N}])`)

func isSelfRelation(raw string) bool {
	value := strings.ToLower(strings.TrimSpace(raw))
	return value == "self" || value == "myself" || value == "my self"
}

func isSelfName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "i", "me", "myself", "self":
		return true
	}
	return false
}

func interpretationClarifications(result Result) []Clarification {
	seen := map[string]bool{}
	if len(result.Interpretation.UnsupportedMediumPhrases) > 0 {
		seen["unsupported_medium"] = true
	}
	if len(result.Interpretation.UnresolvedTimePhrases) > 0 {
		seen["unresolved_time_requires_review"] = true
	}
	selfCandidate := result.AuthorMatch != nil && result.AuthorMatch.Status == "resolved" && result.AuthorMatch.PersonID != nil
	if result.Interpretation.SelfAuthorshipPhrase != nil && !selfCandidate {
		seen["self_identity_unavailable"] = true
	}
	if result.Interpretation.Author != nil && result.Interpretation.Author.Name != nil &&
		isSelfName(*result.Interpretation.Author.Name) && !selfCandidate {
		seen["self_identity_unavailable"] = true
	}
	checkMatch := func(match PersonMatch) {
		if match.Status == "ambiguous" || match.Status == "unresolved" {
			seen[match.Status+"_person"] = true
		}
	}
	if result.AuthorMatch != nil {
		checkMatch(*result.AuthorMatch)
	}
	for _, match := range result.MentionMatches {
		checkMatch(match)
	}
	checkRelations := func(relationships PersonRelationships) {
		for _, relation := range append(append([]RelationshipTerm{}, relationships.ToUser...), relationships.ToAuthor...) {
			switch relation.Status {
			case "unresolved", "proposed":
				if isSelfRelation(relation.Raw) && selfCandidate {
					continue // self is a Person identity, never a relationship term
				}
				seen["unresolved_relationship"] = true
				if isSelfRelation(relation.Raw) {
					seen["self_identity_unavailable"] = true
				}
			case "direction_conflict":
				seen["direction_conflict"] = true
			}
		}
	}
	if result.AuthorRelationships != nil {
		checkRelations(*result.AuthorRelationships)
	}
	for _, mention := range result.MentionRelationships {
		checkRelations(mention)
	}
	return orderedClarifications(seen)
}
