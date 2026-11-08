package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type changingPlanSelf struct {
	selfPreviewPeople
	revokeAfterFirst bool
}

func (p *changingPlanSelf) SelfPerson(ctx context.Context, user uuid.UUID) (*PersonMatch, error) {
	if p.revokeAfterFirst && p.lookups > 0 {
		p.lookups++
		return nil, nil
	}
	return p.selfPreviewPeople.SelfPerson(ctx, user)
}

func TestAutomaticPlanShowsRecheckedSelfDesignationOnlyAsReviewProposal(t *testing.T) {
	id, user := uuid.New(), uuid.New()
	people := &changingPlanSelf{selfPreviewPeople: selfPreviewPeople{chosen: &PersonMatch{Status: "resolved", PersonID: &id, Name: "Ada Example"}}}
	worker := sample()
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("I wrote"), DocumentTypes: []string{"letter"}}
	service := Service{Parser: &parserStub{result: worker}, Persons: people, Now: func() time.Time { return time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC) }}
	store := &automaticPeopleStub{}
	plan, err := service.PlanAutomaticCriteria(context.Background(), user, "letters I wrote", store)
	if err != nil || people.lookups != 2 || plan.SelfAuthorProposal == nil || plan.SelfAuthorProposal.ID != id ||
		plan.SelfAuthorProposal.Name != "Ada Example" || plan.SelfAuthorProposal.MatchedBy != "self_designation" ||
		len(plan.People) != 0 || !containsCode(plan.Unserved, "self_authorship_requires_confirmation") ||
		containsCode(plan.Unserved, "self_authorship_requires_identity") {
		t.Fatal("explicit self designation was ignored or silently made a search criterion", err, plan)
	}
	worker.Interpretation = Interpretation{Author: &PersonIntent{Name: str("me")}}
	service.Parser = &parserStub{result: worker}
	people.lookups = 0
	byMe, err := service.PlanAutomaticCriteria(context.Background(), user, "letters by me", store)
	if err != nil || byMe.SelfAuthorProposal == nil || byMe.SelfAuthorProposal.ID != id ||
		len(byMe.People) != 0 || !containsCode(byMe.Unserved, "self_authorship_requires_confirmation") || people.lookups != 2 {
		t.Fatal("by-me author wording missed a currently designated self Person", byMe, err)
	}
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("I wrote"), DocumentTypes: []string{"letter"}}
	service.Parser = &parserStub{result: worker}
	// No self-author proposal may escape if the user's designation or Person
	// permission changes between interpretation and the diagnostic handoff.
	people.lookups = 0
	people.revokeAfterFirst = true
	if stale, err := service.PlanAutomaticCriteria(context.Background(), user, "letters I wrote", store); !errors.Is(err, ErrStructuredEvidenceChanged) || stale.SelfAuthorProposal != nil {
		t.Fatal("revoked self identity escaped a diagnostic", stale, err)
	}
}

func TestAutomaticPlanDoesNotTurnAboutMeOrConflictingAuthorIntoSelf(t *testing.T) {
	id := uuid.New()
	people := &changingPlanSelf{selfPreviewPeople: selfPreviewPeople{chosen: &PersonMatch{Status: "resolved", PersonID: &id, Name: "Ada Example"}}}
	worker := sample()
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("me")}
	service := Service{Parser: &parserStub{result: worker}, Persons: people}
	store := &automaticPeopleStub{names: map[string]ScopedPeople{"Ada": {People: []ScopedPerson{{ID: uuid.New(), Name: "Ada", MatchedBy: "first_name"}}}}}
	plan, err := service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters about me", store)
	if err != nil || plan.SelfAuthorProposal != nil || people.lookups != 0 || !containsCode(plan.Unserved, "self_authorship_requires_identity") {
		t.Fatal("about me was treated as authorship", plan, err)
	}
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("I wrote"), Author: &PersonIntent{Name: str("Ada")}}
	service.Parser = &parserStub{result: worker}
	plan, err = service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters I wrote by Ada", store)
	if err != nil && !errors.Is(err, ErrInvalidInterpretation) || err == nil &&
		(plan.SelfAuthorProposal != nil || people.lookups != 0 || !containsCode(plan.Unserved, "self_authorship_requires_identity") ||
			len(plan.People) != 1 || plan.People[0].Name != "Ada") {
		t.Fatal("conflicting author was replaced by self or silently accepted", plan, err)
	}
}
