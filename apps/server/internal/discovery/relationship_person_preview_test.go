package discovery

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

type relationshipPreviewPeople struct {
	match *PersonMatch
	calls []string
}

func (p *relationshipPreviewPeople) Candidates(context.Context, uuid.UUID, string) ([]uuid.UUID, error) {
	p.calls = append(p.calls, "name")
	return nil, nil
}
func (p *relationshipPreviewPeople) RelationshipPerson(_ context.Context, _ uuid.UUID, value, raw string) (*PersonMatch, error) {
	p.calls = append(p.calls, value+":"+raw)
	return p.match, nil
}

func TestRelationshipPersonPreviewRequiresExactRoleAndDirection(t *testing.T) {
	wife := uuid.New()
	people := &relationshipPreviewPeople{match: &PersonMatch{Name: "Ada Smith", Status: "resolved", PersonID: &wife}}
	worker := sample()
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my wife"}}}
	run := func(query string) (Result, error) {
		return (Service{Parser: &parserStub{result: worker}, Persons: people}).Interpret(context.Background(), uuid.New(), query)
	}
	result, err := run("letters from my wife")
	if err != nil || result.AuthorMatch == nil || result.AuthorMatch.PersonID == nil || *result.AuthorMatch.PersonID != wife || result.SearchReady || result.CriterionCoverage != "unverified" || len(people.calls) != 1 {
		t.Fatalf("confirmed wife not offered for explicit author review: %v %+v", err, result.AuthorMatch)
	}
	worker.Interpretation = Interpretation{Author: &PersonIntent{
		RelationshipToUser:         []string{"my grandpa"},
		RelationshipToUserMappings: []RelationshipMapping{{Raw: "my grandpa", Value: "grandfather"}},
	}}
	beforeGrandpa := len(people.calls)
	result, err = run("letters from my grandpa")
	if err != nil || result.SearchReady || len(people.calls) != beforeGrandpa+1 || people.calls[beforeGrandpa] != "grandfather:my grandpa" {
		t.Fatalf("approved colloquial author phrase did not use the exact supported directed edge: %v %+v", err, people.calls)
	}
	people.calls = people.calls[:beforeGrandpa]
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my wife"}}}
	for _, query := range []string{"letters mentioning my wife", "letters about my wife"} {
		before := len(people.calls)
		result, err = run(query)
		if err != nil || result.AuthorMatch.PersonID != nil || len(people.calls) != before {
			t.Fatalf("non-author cue resolved wife as author: %q %v", query, err)
		}
	}
	worker.Interpretation = Interpretation{Mentioned: []PersonIntent{{RelationshipToUser: []string{"my wife"}}}}
	result, err = run("letters mentioning my wife")
	if err != nil || len(result.MentionMatches) != 1 || result.MentionMatches[0].PersonID == nil || len(people.calls) != 2 {
		t.Fatalf("explicit mention did not offer permitted wife: %v", err)
	}
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my wife", "my sister"}}}
	before := len(people.calls)
	result, err = run("letters from my wife and my sister")
	if err != nil || result.AuthorMatch.PersonID != nil || len(people.calls) != before {
		t.Fatalf("multiple relationships guessed one author: %v", err)
	}
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my wife"}, Name: str("Ada")}}
	result, err = run("letters from my wife by Ada")
	if err != nil || result.AuthorMatch.PersonID != nil || len(people.calls) != before+1 {
		t.Fatalf("named author replaced with wife: %v", err)
	}
	people.match = &PersonMatch{Name: "my wife", Status: "ambiguous"}
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my wife"}}}
	result, err = run("letters from my wife")
	if err != nil || result.AuthorMatch.PersonID != nil || !hasClarification(result.Clarifications, "ambiguous_person") {
		t.Fatalf("ambiguous relationship guessed a Person: %v", err)
	}
}
