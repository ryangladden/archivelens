package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type parserStub struct {
	result WorkerResult
	called int
}

func (p *parserStub) Parse(_ context.Context, _ string) (WorkerResult, error) {
	p.called++
	return p.result, nil
}

type personStub struct {
	user   uuid.UUID
	names  []string
	people map[string][]uuid.UUID
}

func (p *personStub) Candidates(_ context.Context, user uuid.UUID, name string) ([]uuid.UUID, error) {
	p.user = user
	p.names = append(p.names, name)
	return p.people[name], nil
}

func sample() WorkerResult {
	name := "Ada"
	return WorkerResult{InterpretationVersion: InterpretationVersion,
		EmotionTaxonomyVersion: "emotions-v2", ThemeTaxonomyVersion: "themes-v2", Model: "test-model", ModelVersion: strings.Repeat("a", 64),
		Interpretation: Interpretation{Author: &PersonIntent{Name: &name, RelationshipToUser: []string{"sister"}},
			Mentioned:     []PersonIntent{{RelationshipToAuthor: []string{"wife"}}},
			Emotions:      []TaxonomyIntent{{RequestedTerm: "angry", Label: "angry", Match: "exact", Reason: "requested"}},
			DocumentTypes: []string{"letter"}, Date: &DateIntent{Before: str("1970")}, SemanticQuery: "moving west"}}
}
func str(s string) *string { return &s }

func TestValidateRejectsUntrustedTaxonomyAndDirection(t *testing.T) {
	good := sample()
	if err := Validate(good); err != nil {
		t.Fatal(err)
	}
	good.Interpretation.Date.After = str("1968")
	if err := Validate(good); err != nil {
		t.Fatal("valid multi-year range was rejected", err)
	}
	good.Interpretation.Date.Before = str("1970-01-02")
	good.Interpretation.Date.After = str("1969-12-31")
	if err := Validate(good); err != nil {
		t.Fatal("valid mixed-day range was rejected", err)
	}
	for _, change := range []func(*WorkerResult){
		func(r *WorkerResult) { r.InterpretationVersion = "future" },
		func(r *WorkerResult) { r.ModelVersion = "not-a-digest" },
		func(r *WorkerResult) { r.Interpretation.Emotions[0].Label = "confused" },
		func(r *WorkerResult) { r.Interpretation.Emotions[0].Match = "other" },
		func(r *WorkerResult) { r.Interpretation.Author.RelationshipToAuthor = []string{"wife"} },
		func(r *WorkerResult) { r.Interpretation.DocumentTypes = []string{"audio"} },
		func(r *WorkerResult) { r.Interpretation.Date.Before = str("1970-99-01") },
		func(r *WorkerResult) { r.Interpretation.Date = &DateIntent{Hard: true} },
		func(r *WorkerResult) { r.Interpretation.Date.After = str("1980") },
		func(r *WorkerResult) { r.Interpretation.Date.After = str("1969") }, // no date strictly between years
		func(r *WorkerResult) { r.Interpretation.Mentioned = []PersonIntent{{}} },
		func(r *WorkerResult) { r.Interpretation = Interpretation{} },
	} {
		bad := sample()
		change(&bad)
		if !errors.Is(Validate(bad), ErrInvalidInterpretation) {
			t.Fatal("unsafe interpretation was accepted")
		}
	}
}

func TestEditedInterpretationCannotBypassDeployedVocabulary(t *testing.T) {
	q := sample().Interpretation
	if err := ValidateEditedInterpretation(q); err != nil {
		t.Fatal("valid user edit was rejected", err)
	}
	q.Themes = []TaxonomyIntent{{RequestedTerm: "politics", Label: "unreleased_tag", Match: "exact", Reason: "test"}}
	if !errors.Is(ValidateEditedInterpretation(q), ErrInvalidInterpretation) {
		t.Fatal("user edit bypassed taxonomy validation")
	}
	q.Themes = nil
	q.Date = &DateIntent{Hard: true}
	if !errors.Is(ValidateEditedInterpretation(q), ErrInvalidInterpretation) {
		t.Fatal("user edit accepted an empty hard date filter")
	}
	q.Date = nil
	q.Author.RelationshipToAuthor = []string{"wife"}
	if !errors.Is(ValidateEditedInterpretation(q), ErrInvalidInterpretation) {
		t.Fatal("user edit inverted relationship role")
	}
}

func TestResolveOnlyUnambiguousAccessibleNames(t *testing.T) {
	user, ada, twin1, twin2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	parsed := sample()
	ambiguous := "Alice"
	parsed.Interpretation.Mentioned = append(parsed.Interpretation.Mentioned, PersonIntent{Name: &ambiguous})
	parser := &parserStub{result: parsed}
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {ada}, "Alice": {twin1, twin2}}}
	service := Service{Parser: parser, Persons: people}
	result, err := service.Interpret(context.Background(), user, "letters by Ada")
	if err != nil {
		t.Fatal(err)
	}
	if people.user != user || result.AuthorMatch.Status != "resolved" || *result.AuthorMatch.PersonID != ada ||
		result.MentionMatches[0].Status != "absent" || result.MentionMatches[1].Status != "ambiguous" ||
		result.MentionMatches[1].PersonID != nil {
		t.Fatal("identity resolution guessed or crossed a role")
	}
	if len(people.names) != 2 || parser.called != 1 {
		t.Fatal("unexpected Person lookup")
	}
	if result.RelationshipNormalizationVersion != RelationshipNormalizationVersion ||
		result.RelationshipClassVersion != RelationshipClassVersion ||
		result.AuthorRelationships.ToUser[0].Value != "sister" ||
		result.MentionRelationships[0].ToAuthor[0].Value != "wife" ||
		len(result.MentionRelationships[0].ToUser) != 0 {
		t.Fatal("relationship directions were merged or discarded")
	}
	if _, err := service.Interpret(context.Background(), user, strings.Repeat("x", 201)); !errors.Is(err, ErrInvalidQuery) {
		t.Fatal("oversize query reached worker")
	}
	if parser.called != 1 {
		t.Fatal("invalid query reached worker")
	}
}

func TestInvalidWorkerOutputCannotTriggerPersonLookup(t *testing.T) {
	bad := sample()
	bad.Interpretation.Emotions[0].Label = "unrecognized"
	people := &personStub{}
	_, err := (Service{Parser: &parserStub{result: bad}, Persons: people}).Interpret(context.Background(), uuid.New(), "query")
	if !errors.Is(err, ErrInvalidInterpretation) || len(people.names) != 0 {
		t.Fatal("invalid model output was used")
	}
}
