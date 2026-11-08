package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type automaticPeopleStub struct {
	names         map[string]ScopedPeople
	relations     map[string]ScopedPeople
	nameCalls     map[string]int
	relationCalls map[string]int
	changeName    bool
	fail          bool
}

func (s *automaticPeopleStub) ByName(_ context.Context, _ uuid.UUID, name string) (ScopedPeople, error) {
	if s.fail {
		return ScopedPeople{}, ErrStructuredEvidenceUnavailable
	}
	if s.nameCalls == nil {
		s.nameCalls = map[string]int{}
	}
	s.nameCalls[name]++
	if s.changeName && s.nameCalls[name] > 1 {
		return ScopedPeople{People: []ScopedPerson{}}, nil
	}
	return s.names[name], nil
}
func (s *automaticPeopleStub) ByUserRelationship(_ context.Context, _ uuid.UUID, value string) (ScopedPeople, error) {
	if s.fail {
		return ScopedPeople{}, ErrStructuredEvidenceUnavailable
	}
	if s.relationCalls == nil {
		s.relationCalls = map[string]int{}
	}
	s.relationCalls[value]++
	return s.relations[value], nil
}

func TestAutomaticPlanExpandsAllPermittedNameAndRelationshipMatchesWithoutSelectingIdentity(t *testing.T) {
	user, first, other, unrelated := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	worker := sample()
	worker.Interpretation = Interpretation{
		Author: &PersonIntent{Name: str("William"), RelationshipToUser: []string{"my grandpa"},
			RelationshipToUserMappings: []RelationshipMapping{{Raw: "my grandpa", Value: "grandfather"}}},
		Mentioned:     []PersonIntent{{Name: str("William")}},
		DocumentTypes: []string{"letter"}, Date: &DateIntent{Before: str("1970")},
		Themes: []TaxonomyIntent{{RequestedTerm: "politics", Label: "political_civic_life", Match: "adjacent", Reason: "related"}},
	}
	parser := &parserStub{result: worker}
	store := &automaticPeopleStub{
		names: map[string]ScopedPeople{"William": {People: []ScopedPerson{
			{ID: first, Name: "William First", MatchedBy: "first_name"},
			{ID: other, Name: "Bea William", MatchedBy: "last_name"},
			{ID: unrelated, Name: "Cy", MatchedBy: "private_alias"}}}},
		relations: map[string]ScopedPeople{"grandfather": {People: []ScopedPerson{{ID: other, Name: "Bea William", MatchedBy: "direct_relationship"}}}},
	}
	people := &personStub{people: map[string][]uuid.UUID{"William": {first, other}}}
	service := Service{Parser: parser, Persons: people, Now: func() time.Time { return time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC) }}
	plan, err := service.PlanAutomaticCriteria(context.Background(), user, "letters by William mentioning William from my grandpa about politics before 1970", store)
	if err != nil || parser.called != 1 || plan.ReferenceDate != "2026-11-06" || plan.ScopeLimited || len(plan.Unserved) != 0 ||
		len(plan.People) != 2 || plan.People[0].Role != "author" || len(plan.People[0].NamePeople) != 3 ||
		len(plan.People[0].People) != 1 || plan.People[0].People[0].ID != other ||
		len(plan.People[1].People) != 3 || plan.People[1].Role != "mentioned" ||
		len(plan.People[0].Relations) != 1 || plan.People[0].Relations[0].Value != "grandfather" ||
		len(plan.Themes) != 1 || plan.Themes[0].Match != "adjacent" || plan.Date == nil || plan.Date.Hard ||
		len(plan.DocumentTypes) != 1 || plan.DocumentTypes[0] != "letter" || store.nameCalls["William"] != 4 || store.relationCalls["grandfather"] != 2 {
		t.Fatalf("planning silently selected an identity, dropped near labels, or skipped rechecks: %+v %+v %v", plan, store, err)
	}
	store.changeName = true
	store.nameCalls = nil
	if _, err := service.PlanAutomaticCriteria(context.Background(), user, "letters by William mentioning William from my grandpa about politics before 1970", store); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("private Person/alias changed between plan reads but scope survived", err)
	}
	store.changeName = false
	store.fail = true
	if _, err := service.PlanAutomaticCriteria(context.Background(), user, "letters by William mentioning William from my grandpa about politics before 1970", store); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("failed identity store was mistaken for no matching People", err)
	}
}

func TestAutomaticPlanDoesNotApplyUnsupportedModelMappingOrDropSemanticClause(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{Author: &PersonIntent{RelationshipToUser: []string{"my cousin"},
		RelationshipToUserMappings: []RelationshipMapping{{Raw: "my cousin", Value: "grandfather"}}}, SemanticQuery: "journey to the west"}
	store := &automaticPeopleStub{names: map[string]ScopedPeople{}, relations: map[string]ScopedPeople{}}
	service := Service{Parser: &parserStub{result: worker}, Persons: &personStub{}, Now: func() time.Time { return time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC) }}
	plan, err := service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters from my cousin about a journey to the west", store)
	if err != nil || len(plan.People) != 1 || len(plan.People[0].Relations) != 1 ||
		plan.People[0].Relations[0].Status != "proposed" || len(plan.People[0].People) != 0 || len(store.relationCalls) != 0 ||
		!containsCode(plan.Unserved, "unresolved_relationship") || !containsCode(plan.Unserved, "semantic_lane_unavailable") {
		t.Fatalf("model proposal became a Person/edge or missing semantic intent vanished: %+v %v", plan, err)
	}
}

func TestAutomaticPlanDoesNotSilentlySoftenOrHardFilterConflictingDateIntent(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{DocumentTypes: []string{"letter"}, Date: &DateIntent{Before: str("1970")}}
	service := Service{Parser: &parserStub{result: worker}, Persons: &personStub{}}
	store := &automaticPeopleStub{}
	plan, err := service.PlanAutomaticCriteria(context.Background(), uuid.New(), "only letters before 1970", store)
	if err != nil || plan.Date == nil || plan.Date.Hard || !containsCode(plan.Unserved, "hard_date_requires_confirmation") {
		t.Fatal("model soft date hid the user's explicitly strict bound", plan, err)
	}
	worker.Interpretation.Date.Hard = true
	plan, err = service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters before 1970", store)
	if err != nil || plan.Date == nil || plan.Date.Hard || !containsCode(plan.Unserved, "hard_date_requires_confirmation") {
		t.Fatal("model hard date silently became an executable soft preference", plan, err)
	}
	worker.Interpretation.Date.Hard = false
	plan, err = service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters before 1970", store)
	if err != nil || plan.Date == nil || plan.Date.Hard || containsCode(plan.Unserved, "hard_date_requires_confirmation") {
		t.Fatal("ordinary quoted soft bound required a hard confirmation", plan, err)
	}
}

func containsCode(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
