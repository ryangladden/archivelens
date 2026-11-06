package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type selfPreviewPeople struct {
	chosen  *PersonMatch
	err     error
	lookups int
}

func (p *selfPreviewPeople) Candidates(context.Context, uuid.UUID, string) ([]uuid.UUID, error) {
	p.lookups++
	return nil, nil
}
func (p *selfPreviewPeople) SelfPerson(context.Context, uuid.UUID) (*PersonMatch, error) {
	p.lookups++
	return p.chosen, p.err
}

func TestPreviewSelfIsExplicitPrivateProposalNotWorkerIdentityOrSearchGrant(t *testing.T) {
	id := uuid.New()
	people := &selfPreviewPeople{chosen: &PersonMatch{Name: "Ryan Gladden", Status: "resolved", PersonID: &id}}
	worker := sample()
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("I wrote")}
	service := Service{Parser: &parserStub{result: worker}, Persons: people}
	user := uuid.New()
	result, err := service.Interpret(context.Background(), user, "letters I wrote")
	if err != nil || result.AuthorMatch == nil || result.AuthorMatch.PersonID == nil || *result.AuthorMatch.PersonID != id ||
		hasClarification(result.Clarifications, "self_identity_unavailable") || result.CriterionCoverage != "unverified" || result.SearchReady ||
		result.ReviewChecklist[0].Status != "proposal_present" {
		t.Fatalf("explicit self proposal unavailable or treated as search grant: %v %+v", err, result.AuthorMatch)
	}
	if people.lookups != 1 {
		t.Fatalf("unexpected identity lookups: %d", people.lookups)
	}

	for _, check := range []struct {
		query  string
		intent Interpretation
	}{
		{"letters about me by Ada", Interpretation{SelfAuthorshipPhrase: str("me")}},
		{"letters I wrote by Ada", Interpretation{SelfAuthorshipPhrase: str("I wrote"), Author: &PersonIntent{Name: str("Ada")}}},
		{"audio letters I wrote", Interpretation{SelfAuthorshipPhrase: str("I wrote"), UnsupportedMediumPhrases: []string{"audio"}}},
		{"letters I wrote", Interpretation{DocumentTypes: []string{"letter"}}},
	} {
		before := people.lookups
		worker.Interpretation = check.intent
		result, err := (Service{Parser: &parserStub{result: worker}, Persons: people}).Interpret(context.Background(), user, check.query)
		if err != nil || result.AuthorMatch != nil && result.AuthorMatch.PersonID != nil || people.lookups != before {
			t.Fatalf("unanchored, conflicting, unsupported or omitted self intent resolved: %q %v", check.query, err)
		}
	}
	worker.Interpretation = Interpretation{Author: &PersonIntent{Name: str("me")}}
	result, err = (Service{Parser: &parserStub{result: worker}, Persons: people}).Interpret(context.Background(), user, "letters by me")
	if err != nil || result.AuthorMatch.PersonID == nil || hasClarification(result.Clarifications, "self_identity_unavailable") {
		t.Fatalf("explicit by-me cue not proposed: %v", err)
	}
	people.chosen = nil // designation removed or Person access revoked
	result, err = (Service{Parser: &parserStub{result: worker}, Persons: people}).Interpret(context.Background(), user, "letters by me")
	if err != nil || result.AuthorMatch.PersonID != nil || !hasClarification(result.Clarifications, "self_identity_unavailable") {
		t.Fatalf("revoked self identity was returned: %v", err)
	}
	people.err = errors.New("private context unavailable")
	if _, err = (Service{Parser: &parserStub{result: worker}, Persons: people}).Interpret(context.Background(), user, "letters by me"); err == nil {
		t.Fatal("dependency failure was treated as missing self")
	}
}
