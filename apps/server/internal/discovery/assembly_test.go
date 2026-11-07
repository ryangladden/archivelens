package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func assembledFixture(id uuid.UUID) AssemblyRequest {
	decisions := []ReviewDecision{}
	for _, item := range reviewChecklist(Interpretation{}) {
		status := "not_requested"
		if item.Criterion == "author" || item.Criterion == "document_type" {
			status = "selected"
		}
		decisions = append(decisions, ReviewDecision{Criterion: item.Criterion, Status: status})
	}
	return AssemblyRequest{Query: "letters by Ada", ReferenceDate: "2026-11-06", Decisions: decisions,
		Author:    &ReviewedPerson{Name: "Ada", PersonID: id.String(), RelationshipToUser: []string{}},
		Mentioned: []ReviewedPerson{}, DocumentTypes: []string{"letter"}, Emotions: []ReviewedLabel{}, Themes: []ReviewedLabel{},
		SemanticQuery: "", ConfirmUserReview: true}
}

func TestAssemblyRejectsIncompleteInventedCriteriaAndRechecksIdentity(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	parser := &parserStub{result: sample()}
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {id}}}
	service := Service{Parser: parser, Persons: people, Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	input := assembledFixture(id)
	result, err := service.AssembleReview(context.Background(), user, input)
	if err != nil || result.NeedsReview || result.SearchReady || result.CriterionCoverage != "unverified" ||
		result.ReviewVersion != AssemblyVersion || len(result.Decisions) != 8 || parser.called != 0 || len(people.names) != 0 || len(people.selected) != 1 || people.user != user {
		t.Fatal("assembly trusted worker, skipped permission or became a search grant", err)
	}
	input.Medium = &ReviewedMedium{Phrase: "audio", Decision: "unsupported_medium"}
	input.Query = "audio letters by Ada"
	input.Decisions[4].Status = "needs_review" // medium
	result, err = service.AssembleReview(context.Background(), user, input)
	if err != nil || !result.NeedsReview || result.SearchReady {
		t.Fatal("unsupported medium was marked resolved", err)
	}
	people.people["Ada"] = nil
	if _, err := service.AssembleReview(context.Background(), user, input); !errors.Is(err, ErrInvalidAssembly) {
		t.Fatal("revoked Person survived reassembly")
	}
	before := len(people.selected)
	for _, change := range []func(*AssemblyRequest){
		func(r *AssemblyRequest) { r.Decisions = r.Decisions[:7] },
		func(r *AssemblyRequest) { r.Decisions[0].Status = "not_requested" },
		func(r *AssemblyRequest) { r.Decisions[0].Criterion = "theme" },
		func(r *AssemblyRequest) { r.Decisions[4].Status = "selected" },
		func(r *AssemblyRequest) { r.Medium.Decision = "topic_only" },
		func(r *AssemblyRequest) { r.Author.PersonID = "not-a-canonical-uuid" },
		func(r *AssemblyRequest) { r.Author.RelationshipToUser = []string{"author's wife"} },
		func(r *AssemblyRequest) { r.DocumentTypes = []string{"audio"} },
		func(r *AssemblyRequest) {
			r.Themes = []ReviewedLabel{{RequestedTerm: "politics", Label: "angry", Match: "exact"}}
			r.Decisions[6].Status = "selected"
		},
		func(r *AssemblyRequest) {
			r.Date = &ReviewedDate{Before: "1970", After: "1970", Hard: boolPointer(true)}
			r.Decisions[3].Status = "selected"
		},
	} {
		clone := assembledFixture(id)
		clone.Query = "audio letters by Ada"
		clone.Medium = &ReviewedMedium{Phrase: "audio", Decision: "unsupported_medium"}
		clone.Decisions[4].Status = "needs_review"
		change(&clone)
		if !errors.Is(ValidateAssembly(clone), ErrInvalidAssembly) {
			t.Fatal("unreviewed or unsafe category accepted")
		}
	}
	if len(people.selected) != before {
		t.Fatal("invalid review reached Person lookup")
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.AssembleReview(context.Background(), user, input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("old assembly crossed midnight")
	}
}
func TestAssemblyRejectsDuplicateRelationshipOnlyAlternativesWithoutConflatingDirections(t *testing.T) {
	input := assembledFixture(uuid.New())
	input.Author.RelationshipToUser = []string{"wife", "my wife"}
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("synonyms gave one selected author two identical relationships")
	}
	input.Author = &ReviewedPerson{RelationshipToUser: []string{"wife"}}
	input.AuthorAlternatives = []ReviewedPerson{{RelationshipToUser: []string{"my wife"}}}
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("duplicate relationship-only authors became separate alternatives")
	}
	input.AuthorAlternatives = []ReviewedPerson{{RelationshipToUser: []string{"family member"}}}
	if err := ValidateAssembly(input); err != nil {
		t.Fatal("different reviewed author alternatives were dropped", err)
	}
	input.Mentioned = []ReviewedPerson{{RelationshipToUser: []string{"wife"}}, {RelationshipToUser: []string{"my wife"}}}
	selectedReview(&input, "mentioned_people")
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("duplicate relationship-only mentions became separate alternatives")
	}
	input.Mentioned = []ReviewedPerson{{RelationshipToUser: []string{"my wife"}, RelationshipToAuthor: []string{"author's wife"}}}
	if err := ValidateAssembly(input); err != nil {
		t.Fatal("two explicitly different relationship directions were conflated", err)
	}
}

func TestAssemblyRechecksEveryOptionalReviewedAuthorAndRetainsLegacyDrafts(t *testing.T) {
	user, ada, bea, cy := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {ada}, "Private Bea": {bea}, "Private Cy": {cy}}}
	service := Service{Parser: &parserStub{}, Persons: people, Now: func() time.Time { return time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC) }}
	input := assembledFixture(ada)
	input.AuthorAlternatives = []ReviewedPerson{{Name: "Private Bea", PersonID: bea.String()}, {Name: "Private Cy", PersonID: cy.String()}}
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseAssemblyRequest(encoded)
	if err != nil || len(parsed.AuthorAlternatives) != 2 {
		t.Fatal("strict parser discarded optional author edits", err)
	}
	result, err := service.AssembleReview(context.Background(), user, parsed)
	if err != nil || result.SearchReady || len(people.selected) != 3 {
		t.Fatal("not every selected author was authorized", err)
	}
	people.people["Private Cy"] = nil
	if _, err := service.AssembleReview(context.Background(), user, parsed); !errors.Is(err, ErrInvalidAssembly) {
		t.Fatal("revoked second author survived review", err)
	}
	parsed.AuthorAlternatives[1].PersonID = bea.String()
	if !errors.Is(ValidateAssembly(parsed), ErrInvalidAssembly) {
		t.Fatal("duplicate selected author identity accepted")
	}
	legacy, err := json.Marshal(assembledFixture(ada))
	if err != nil {
		t.Fatal(err)
	}
	if reopened, err := ParseAssemblyRequest(legacy); err != nil || len(reopened.AuthorAlternatives) != 0 {
		t.Fatal("legacy review draft format was broken", err)
	}
}

func TestAssemblyRejectsEmptyAttestationButKeepsUnsupportedOnlyDraftUnresolved(t *testing.T) {
	input := assembledFixture(uuid.New())
	input.Author = nil
	input.DocumentTypes = []string{}
	for index := range input.Decisions {
		input.Decisions[index].Status = "not_requested"
	}
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("all-absent review was incorrectly considered meaningful")
	}
	input.Query = "an audio interview"
	input.Decisions[4].Status = "needs_review"
	input.Medium = &ReviewedMedium{Phrase: "audio interview", Decision: "unsupported_medium"}
	result, err := (Service{Parser: &parserStub{}, Persons: &personStub{},
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}).
		AssembleReview(context.Background(), uuid.New(), input)
	if err != nil || !result.NeedsReview || result.SearchReady {
		t.Fatal("unsupported-only review was unblocked or discarded", err)
	}
}

func TestAssemblyAllowsRelationshipOnlyIntentWithoutInventingPerson(t *testing.T) {
	input := assembledFixture(uuid.New())
	input.Author = &ReviewedPerson{RelationshipToUser: []string{"family member"}}
	input.Mentioned = []ReviewedPerson{{RelationshipToAuthor: []string{"author's wife"}}}
	input.Decisions[1].Status = "selected"
	people := &personStub{}
	service := Service{Parser: &parserStub{}, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	result, err := service.AssembleReview(context.Background(), uuid.New(), input)
	if err != nil || result.SearchReady || len(people.selected) != 0 || len(people.names) != 0 {
		t.Fatal("relationship-only request invented a Person or edge", err)
	}
	input.Author.Name = "Ada"
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("name without permission-rechecked ID was accepted")
	}
	input.Author.Name, input.Author.PersonID = "", uuid.New().String()
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("ID without name was accepted")
	}
	input.Author.PersonID = ""
	input.Author.RelationshipToUser = nil
	if !errors.Is(ValidateAssembly(input), ErrInvalidAssembly) {
		t.Fatal("empty Person selection was accepted")
	}
}

func boolPointer(b bool) *bool { return &b }

func TestAssemblyStrictNestedJSONAndExplicitAllCategories(t *testing.T) {
	input := assembledFixture(uuid.New())
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseAssemblyRequest(data)
	if err != nil || len(parsed.Decisions) != 8 {
		t.Fatal("valid canonical assembly rejected", err)
	}
	parsed.ConfirmUserReview = false
	if !errors.Is(ValidateAssembly(parsed), ErrInvalidAssembly) {
		t.Fatal("unconfirmed review accepted")
	}
	for index, body := range []string{
		strings.Replace(string(data), `"confirm_user_review":true`, `"confirm_user_review":null`, 1),
		strings.Replace(string(data), `"person_id":`, `"model":"private","person_id":`, 1),
		strings.Replace(string(data), `"status":"selected"`, `"status":"selected","status":"not_requested"`, 1),
		strings.Replace(string(data), `"criterion":"author"`, `"Criterion":"theme","criterion":"author"`, 1),
		strings.Replace(string(data), `"query":"letters by Ada"`, `"Query":"private","query":"letters by Ada"`, 1),
		string(data) + strings.Repeat("x", 12288),
	} {
		if _, err := ParseAssemblyRequest([]byte(body)); !errors.Is(err, ErrInvalidAssembly) {
			t.Fatalf("ambiguous assembly JSON accepted at case %d", index)
		}
	}
}
