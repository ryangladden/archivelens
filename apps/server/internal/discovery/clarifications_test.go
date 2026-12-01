package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPhase1TypedClarificationsRequireQuotedSourcesAndWithholdUnsafeFilters(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.UnsupportedMediumPhrases = []string{"audio interview"}
	parsed.Interpretation.UnresolvedTimePhrases = []string{"last year"}
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {uuid.New()}}}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "audio interview by Ada from last year")
	if err != nil || !hasClarification(result.Clarifications, "unsupported_medium") ||
		!hasClarification(result.Clarifications, "unresolved_time_requires_review") ||
		result.Interpretation.Date != nil || result.AuthorMatch.PersonID != nil || len(people.names) != 0 {
		t.Fatal("typed unsupported medium/time became a date or confirmed author", err)
	}
	parsed.Interpretation.UnresolvedTimePhrases = []string{"last summer"}
	if _, err := (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "audio interview by Ada from last year"); !errors.Is(err, ErrInvalidInterpretation) {
		t.Fatal("unquoted model clarification escaped validation", err)
	}
	parsed.Interpretation.UnresolvedTimePhrases = nil
	parsed.Interpretation.UnsupportedMediumPhrases = nil
	parsed.Interpretation.SelfAuthorshipPhrase = str("I wrote")
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "letters by Ada that I wrote before 1970")
	if err != nil || !hasClarification(result.Clarifications, "self_identity_unavailable") ||
		result.AuthorMatch.PersonID != nil || len(people.names) != 0 {
		t.Fatal("typed self-authorship resolved a model-proposed author", err)
	}
}

func TestPhase1NoKeywordPreflightButStillRejectsGuessedDatesAndSelfIdentities(t *testing.T) {
	user, ada := uuid.New(), uuid.New()
	base := sample()
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {ada}}}
	for _, query := range []string{"Letters from last year", "Letters from yesterday", "An audio interview of Ada"} {
		result, err := (Service{Parser: &parserStub{result: base}, Persons: people}).Interpret(context.Background(), user, query)
		if err != nil || result.Interpretation.Date != nil ||
			!hasClarification(result.Clarifications, "date_requires_clarification") ||
			(result.AuthorMatch != nil && result.AuthorMatch.PersonID != nil) {
			t.Fatalf("unquoted date or unconfirmed author from %q was accepted: %v", query, err)
		}
		if hasClarification(result.Clarifications, "relative_date_requires_reference") ||
			hasClarification(result.Clarifications, "unsupported_medium") {
			t.Fatal("Go still inferred intent from a keyword")
		}
	}
	base.Interpretation.Author.Name = str("me")
	base.Interpretation.Author.RelationshipToUser = nil
	base.Interpretation.Date = nil
	self := &personStub{people: map[string][]uuid.UUID{"me": {uuid.New()}}}
	result, err := (Service{Parser: &parserStub{result: base}, Persons: self}).Interpret(context.Background(), user, "letters by me")
	if err != nil || result.AuthorMatch.PersonID != nil || len(self.names) != 0 ||
		!hasClarification(result.Clarifications, "self_identity_unavailable") {
		t.Fatal("model-proposed self name reached the Person store", err)
	}
}

func TestPhase1NeverUsesUnquotedOrInferredAbsoluteDate(t *testing.T) {
	parsed := sample()
	for _, query := range []string{"letters in 1969", "letters in 1970", "letters after 1970", "letters from the 1970s", "letters before 1970-01-01", "letters about moving west"} {
		result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
			Interpret(context.Background(), uuid.New(), query)
		if err != nil || result.Interpretation.Date != nil ||
			!hasClarification(result.Clarifications, "date_requires_clarification") {
			t.Fatalf("unquoted model date was retained for %q: %v", query, err)
		}
	}
}

func TestPhase1DropsUnrequestedTypesAndTaxonomyTerms(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Date = nil
	parsed.Interpretation.Themes = []TaxonomyIntent{{RequestedTerm: "politics", Label: "political_civic_life", Match: "exact", Reason: "requested"}}
	service := Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}
	result, err := service.Interpret(context.Background(), uuid.New(), "journals about moving west")
	if err != nil || len(result.Interpretation.DocumentTypes) != 0 || len(result.Interpretation.Emotions) != 0 ||
		len(result.Interpretation.Themes) != 0 || !hasClarification(result.Clarifications, "unanchored_document_type") ||
		!hasClarification(result.Clarifications, "unanchored_taxonomy_term") {
		t.Fatal("model-only type or taxonomy term became a criterion", err)
	}
	result, err = service.Interpret(context.Background(), uuid.New(), "angry letters about politics")
	if err != nil || len(result.Interpretation.DocumentTypes) != 1 || len(result.Interpretation.Emotions) != 1 ||
		len(result.Interpretation.Themes) != 1 || result.ClarificationRequired {
		t.Fatal("explicit type and requested taxonomy terms were discarded", err)
	}
	if len(parsed.Interpretation.Emotions) != 1 || len(parsed.Interpretation.DocumentTypes) != 1 {
		t.Fatal("anchoring changed the parser-owned result")
	}
}

func TestPhase1GoDoesNotInferOmittedIntentsFromQueryKeywords(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Date = nil
	parsed.Interpretation.Emotions = nil
	parsed.Interpretation.Themes = nil
	parsed.Interpretation.DocumentTypes = nil
	people := &personStub{}
	for _, query := range []string{
		"Letters by Ada", "Letters mentioning Ada", "letters and journals",
		"Written documents about politics", "letters about a loved one's passing",
	} {
		result, err := (Service{Parser: &parserStub{result: parsed}, Persons: people}).Interpret(context.Background(), uuid.New(), query)
		if err != nil || result.Interpretation.Author != nil || len(result.Interpretation.DocumentTypes) != 0 ||
			len(result.Interpretation.Themes) != 0 || len(people.names) != 0 ||
			hasClarification(result.Clarifications, "missing_author_intent") ||
			hasClarification(result.Clarifications, "missing_requested_theme") ||
			hasClarification(result.Clarifications, "missing_requested_document_type") {
			t.Fatalf("Go inferred model-omitted intent from %q: %v", query, err)
		}
	}
}

func TestPhase1UnreviewedExactTaxonomyMappingCannotBecomeExactCriterion(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Date = nil
	parsed.Interpretation.Emotions = []TaxonomyIntent{{RequestedTerm: "upset", Label: "angry", Match: "exact", Reason: "model guessed"}}
	parsed.Interpretation.DocumentTypes = nil
	service := Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}
	result, err := service.Interpret(context.Background(), uuid.New(), "documents about feeling upset")
	if err != nil || result.Interpretation.Emotions[0].Match != "adjacent" ||
		result.TaxonomyMappingVersion != TaxonomyMappingVersion ||
		!hasClarification(result.Clarifications, "taxonomy_mapping_requires_review") ||
		parsed.Interpretation.Emotions[0].Match != "exact" {
		t.Fatal("unreviewed upset-to-angry mapping stayed exact or mutated parser result", err)
	}
	parsed.Interpretation.Themes = []TaxonomyIntent{{RequestedTerm: "politics", Label: "political_civic_life", Match: "exact", Reason: "requested"}}
	parsed.Interpretation.Emotions = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "documents about politics")
	if err != nil || result.Interpretation.Themes[0].Match != "exact" || result.ClarificationRequired {
		t.Fatal("reviewed politics synonym was dropped", err)
	}
}

func TestPhase1ReviewedBereavementPhraseIsExactButGriefAloneIsNot(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Emotions = nil
	parsed.Interpretation.Date = nil
	parsed.Interpretation.DocumentTypes = nil
	parsed.Interpretation.Themes = []TaxonomyIntent{{RequestedTerm: "grieving a loved one’s passing", Label: "bereavement", Match: "exact", Reason: "requested"}}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters about grieving a loved one’s passing")
	if err != nil || result.Interpretation.Themes[0].Match != "exact" ||
		hasClarification(result.Clarifications, "taxonomy_mapping_requires_review") ||
		hasClarification(result.Clarifications, "missing_requested_theme") {
		t.Fatal("explicit death phrasing was downgraded", err)
	}
	parsed.Interpretation.Themes[0].RequestedTerm = "grieving"
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters about grieving")
	if err != nil || result.Interpretation.Themes[0].Match != "adjacent" ||
		!hasClarification(result.Clarifications, "taxonomy_mapping_requires_review") ||
		hasClarification(result.Clarifications, "missing_requested_theme") {
		t.Fatal("grief alone became verified death", err)
	}
	parsed.Interpretation.Themes = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters about a loved one's passing")
	if err != nil || len(result.Interpretation.Themes) != 0 ||
		hasClarification(result.Clarifications, "missing_requested_theme") {
		t.Fatal("Go inferred a missing theme from a query keyword", err)
	}
}

func TestPhase1DateDirectionAndHardExclusionRequireUserCues(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Date.Hard = true
	parsed.Interpretation.Emotions = nil
	service := Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}
	result, err := service.Interpret(context.Background(), uuid.New(), "letters before 1970")
	if err != nil || result.Interpretation.Date == nil || result.Interpretation.Date.Hard ||
		!parsed.Interpretation.Date.Hard || !hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("model hard exclusion was accepted without a user cue", err)
	}
	result, err = service.Interpret(context.Background(), uuid.New(), "only letters before 1970")
	if err != nil || result.Interpretation.Date == nil || !result.Interpretation.Date.Hard ||
		hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("explicit hard date cue was dropped", err)
	}
	result, err = service.Interpret(context.Background(), uuid.New(), "only letters, before 1970")
	if err != nil || result.Interpretation.Date == nil || result.Interpretation.Date.Hard ||
		!hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("unscoped only changed a date into a hard exclusion", err)
	}
	parsed.Interpretation.Date.Hard = false
	result, err = service.Interpret(context.Background(), uuid.New(), "only letters before 1970")
	if err != nil || result.Interpretation.Date == nil || result.Interpretation.Date.Hard ||
		!hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("worker silently dropped a user-requested hard date", err)
	}
	parsed.Interpretation.Date.After = str("1969")
	parsed.Interpretation.Date.Before = str("1971")
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters after 1969 and before 1971")
	if err != nil || result.Interpretation.Date == nil || result.ClarificationRequired ||
		result.CriterionCoverage != "unverified" || result.SearchReady {
		t.Fatal("bounded query incorrectly became search-ready or lost its date", err)
	}
	parsed.Interpretation.Date.Hard = true
	result, err = service.Interpret(context.Background(), uuid.New(), "only letters after 1969 and before 1971")
	if err != nil || result.Interpretation.Date == nil || result.Interpretation.Date.Hard ||
		!hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("single strict cue hard-filtered both date bounds", result, err)
	}
	result, err = service.Interpret(context.Background(), uuid.New(), "only letters after 1969 and only letters before 1971")
	if err != nil || result.Interpretation.Date == nil || !result.Interpretation.Date.Hard ||
		hasClarification(result.Clarifications, "hard_date_requires_confirmation") {
		t.Fatal("two independently strict bounds were dropped", result, err)
	}
	parsed.Interpretation.Date.Hard = false
	parsed.Interpretation.Date.After = nil
	for _, query := range []string{"letters after 1969 and before 1971", "letters before 1971 after 1969"} {
		result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
			Interpret(context.Background(), uuid.New(), query)
		if err != nil || result.Interpretation.Date != nil ||
			!hasClarification(result.Clarifications, "date_requires_clarification") {
			t.Fatalf("worker silently dropped explicit date bound in %q: %v", query, err)
		}
	}
	parsed.Interpretation.Date = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters before 1971")
	if err != nil || !hasClarification(result.Clarifications, "date_requires_clarification") {
		t.Fatal("worker omitted an explicit directed date bound", err)
	}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from the 1970s")
	if err != nil || hasClarification(result.Clarifications, "date_requires_clarification") ||
		result.CriterionCoverage != "unverified" || result.SearchReady {
		t.Fatal("Go inferred a decade or treated an omission as coverage", err)
	}
}

func TestPhase1DoesNotNormalizeModelInventedRelationship(t *testing.T) {
	parsed := sample()
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from my grandpa")
	if err != nil || result.AuthorRelationships.ToUser[0].Status != "unresolved" ||
		result.AuthorRelationships.ToUser[0].Value != "" || !hasClarification(result.Clarifications, "unresolved_relationship") {
		t.Fatal("model-invented sister relationship was normalized", err)
	}
	parsed.Interpretation.Author.RelationshipToUser = []string{"grandfather"}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from my grandpa")
	if err != nil || result.AuthorRelationships.ToUser[0].Status != "unresolved" {
		t.Fatal("model-translated grandpa into unquoted grandfather", err)
	}
	parsed.Interpretation.Author.RelationshipToUser = []string{"my grandpa"}
	parsed.Interpretation.Author.RelationshipToUserMappings = []RelationshipMapping{{Raw: "my grandpa", Value: "grandfather"}}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from my grandpa")
	if err != nil || result.AuthorRelationships.ToUser[0].Status != "exact" || result.AuthorRelationships.ToUser[0].Value != "grandfather" || result.SearchReady {
		t.Fatal("quoted grandpa did not map safely to the supported relationship as a review-only proposal", err)
	}
	parsed.Interpretation.Author.RelationshipToUserMappings[0].Value = "father"
	if !errors.Is(Validate(parsed), ErrInvalidInterpretation) {
		t.Fatal("model-proposed wrong grandfather mapping was accepted")
	}
	parsed.Interpretation.Author.RelationshipToUserMappings[0].Value = "grandfather"
	parsed.Interpretation.Author.RelationshipToUserMappings[0].Raw = "my wife"
	if !errors.Is(Validate(parsed), ErrInvalidInterpretation) {
		t.Fatal("model mapping invented an unquoted source phrase")
	}
	parsed.Interpretation.Author.RelationshipToUserMappings[0].Raw = "my cousin"
	parsed.Interpretation.Author.RelationshipToUser[0] = "my cousin"
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from my cousin")
	if err != nil || result.AuthorRelationships.ToUser[0].Status != "proposed" ||
		result.AuthorRelationships.ToUser[0].Value != "grandfather" ||
		!hasClarification(result.Clarifications, "unresolved_relationship") || result.SearchReady {
		t.Fatal("unknown colloquial mapping became confirmed evidence instead of a visible model proposal", err)
	}
	parsed.Interpretation.Author.RelationshipToUserMappings[0].Value = "not_a_relationship"
	if !errors.Is(Validate(parsed), ErrInvalidInterpretation) {
		t.Fatal("unknown relationship value was accepted")
	}
}

func TestPhase1DoesNotInvertRelationshipDirectionWhenRawTermIsQuoted(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = []PersonIntent{{RelationshipToUser: []string{"wife"}}}
	parsed.Interpretation.Date = nil
	parsed.Interpretation.Emotions = nil
	service := Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}
	result, err := service.Interpret(context.Background(), uuid.New(), "letters mentioning the author's wife")
	if err != nil || result.MentionRelationships[0].ToUser[0].Value != "" ||
		!hasClarification(result.Clarifications, "unresolved_relationship") {
		t.Fatal("author's wife was treated as the user's wife", err)
	}
	parsed.Interpretation.Mentioned = []PersonIntent{{RelationshipToAuthor: []string{"wife"}}}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters mentioning the author's wife")
	if err != nil || result.MentionRelationships[0].ToAuthor[0].Value != "wife" {
		t.Fatal("explicit relationship to author was discarded", err)
	}
	parsed.Interpretation.Author = &PersonIntent{RelationshipToUser: []string{"family member"}}
	parsed.Interpretation.Mentioned = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), "letters from a family member")
	if err != nil || result.AuthorRelationships.ToUser[0].Status != "class" || result.ClarificationRequired {
		t.Fatal("explicit broad family class was discarded", err)
	}
}

func TestPhase1SelfAuthorshipDoesNotInvertMyWifeRelationship(t *testing.T) {
	query := "Journal entries I wrote about moving with my wife in the 2020s"
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = []PersonIntent{{RelationshipToUser: []string{"my wife"}}}
	parsed.Interpretation.DocumentTypes = []string{"journal"}
	parsed.Interpretation.Date = nil
	parsed.Interpretation.SelfAuthorshipPhrase = str("I wrote")
	parsed.Interpretation.UnresolvedTimePhrases = []string{"the 2020s"}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), query)
	if err != nil || len(result.MentionRelationships) != 1 ||
		result.MentionRelationships[0].ToUser[0].Value != "wife" ||
		!hasClarification(result.Clarifications, "self_identity_unavailable") ||
		!hasClarification(result.Clarifications, "unresolved_time_requires_review") {
		t.Fatal("quoted my-wife edge or typed clarification was discarded", err)
	}
	parsed.Interpretation.Mentioned = []PersonIntent{{RelationshipToAuthor: []string{"wife"}}}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).
		Interpret(context.Background(), uuid.New(), query)
	if err != nil || result.MentionRelationships[0].ToAuthor[0].Value != "" ||
		!hasClarification(result.Clarifications, "unresolved_relationship") {
		t.Fatal("worker-inverted 'my wife' became an author edge", err)
	}
}

func TestPhase1DoesNotTurnMentionIntoAuthorOrAuthorIntoMention(t *testing.T) {
	personID := uuid.New()
	parsed := sample()
	parsed.Interpretation.Author.RelationshipToUser = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Date = nil
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {personID}}}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "letters mentioning Ada")
	if err != nil || result.AuthorMatch.Status != "unresolved" || result.AuthorMatch.PersonID != nil || len(people.names) != 0 {
		t.Fatal("mentioned Person became a confirmed author", err)
	}
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = []PersonIntent{{Name: str("Ada")}}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "letters by Ada")
	if err != nil || result.MentionMatches[0].Status != "unresolved" || result.MentionMatches[0].PersonID != nil || len(people.names) != 0 {
		t.Fatal("author became a confirmed mention", err)
	}
	parsed.Interpretation.Author = &PersonIntent{Name: str("Ada")}
	parsed.Interpretation.Mentioned = nil
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: people}).
		Interpret(context.Background(), uuid.New(), "Ada's letters")
	if err != nil || result.AuthorMatch.Status != "resolved" || *result.AuthorMatch.PersonID != personID {
		t.Fatal("explicit author possessive failed to resolve", err)
	}
}

func TestPhase1NeverResolvesNamesNotQuotedInTheUserQuery(t *testing.T) {
	for _, tc := range []struct {
		query, name string
		want        bool
	}{
		{"letters by Ada", "Ada", true}, {"Ada's journal", "Ada", true},
		{"letters by ADA SMITH", "Ada Smith", true},
		{"letters by Adaline", "Ada", false}, {"letters about the west", "Ada", false},
		{"letters from Émile", "Émile", true},
	} {
		if got := quotedNameInQuery(tc.query, tc.name); got != tc.want {
			t.Fatalf("name %q in %q: got %v, want %v", tc.name, tc.query, got, tc.want)
		}
	}
	parsed := sample()
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {uuid.New()}}}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: people}).Interpret(context.Background(), uuid.New(), "letters about moving west")
	if err != nil || result.AuthorMatch.PersonID != nil || result.AuthorMatch.Status != "unresolved" ||
		!result.ClarificationRequired || len(people.names) != 0 {
		t.Fatal("model-invented author name reached the Person store", err)
	}
}

func TestPhase1PreviewDoesNotGuessSelfOrUnsupportedRelationships(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author.Name = nil
	parsed.Interpretation.Author.RelationshipToUser = []string{"self"}
	result, err := (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).Interpret(context.Background(), uuid.New(), "journal I wrote")
	if err != nil || !result.ClarificationRequired || result.AuthorMatch.PersonID != nil ||
		!hasClarification(result.Clarifications, "self_identity_unavailable") ||
		!hasClarification(result.Clarifications, "unresolved_relationship") {
		t.Fatal("unsupported self identity was silently resolved", err)
	}
	parsed.Interpretation.Author.RelationshipToUser = []string{"my pops"}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{}}).Interpret(context.Background(), uuid.New(), "letters from my pops")
	if err != nil || !result.ClarificationRequired || result.AuthorRelationships.ToUser[0].Value != "" ||
		!hasClarification(result.Clarifications, "unresolved_relationship") {
		t.Fatal("ambiguous colloquial relationship was guessed", err)
	}
}

func hasClarification(items []Clarification, code string) bool {
	for _, item := range items {
		if item.Code == code {
			return true
		}
	}
	return false
}
