package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type mixedDependentSources struct {
	directed, named []uuid.UUID
	queries         []StructuredCandidateQuery
	failNamed       bool
}

func (s *mixedDependentSources) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	s.queries = append(s.queries, q)
	if q.MentionID != uuid.Nil {
		if s.failNamed {
			return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
		}
		return CandidateSelection[uuid.UUID]{Items: append([]uuid.UUID(nil), s.named...)}, nil
	}
	return CandidateSelection[uuid.UUID]{Items: append([]uuid.UUID(nil), s.directed...)}, nil
}
func TestAutomaticUnnamedAuthorRelativeAndIndependentMentionRetainBothClauses(t *testing.T) {
	author, relative, ada, other, depDoc, namedDoc, bothDoc, reverseDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	people := []ScopedPerson{{ID: ada, Name: "Ada One", MatchedBy: "first_name"}, {ID: other, Name: "Other Ada", MatchedBy: "private_alias"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ada": people}, calls: map[string]int{}}
	source := &mixedDependentSources{directed: []uuid.UUID{depDoc, bothDoc, reverseDoc}, named: []uuid.UUID{namedDoc, bothDoc, reverseDoc}}
	evidence := map[uuid.UUID]StructuredEvidence{
		depDoc:     {DocumentID: depDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: relative, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: relative, Scope: "to_author", Relationship: "sister"}}},
		namedDoc:   {DocumentID: namedDoc, People: []ConfirmedAssociation{{PersonID: ada, Role: "mention"}}},
		bothDoc:    {DocumentID: bothDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: relative, Role: "mention"}, {PersonID: other, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: relative, Scope: "to_author", Relationship: "sister"}}},
		reverseDoc: {DocumentID: reverseDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: relative, Role: "mention"}, {PersonID: ada, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: relative, ToPersonID: author, Scope: "to_author", Relationship: "sister"}}},
	}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source, Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := authorRelativePlan()
	plan.Query = "letters mentioning the author's sister and mentioning Ada"
	plan.People = append(plan.People, AutomaticPersonCriterion{Role: "mentioned", Position: 1, Name: "Ada", NameStatus: "quoted", NamePeople: people, People: people})
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 4 || !slices.Equal(got.MentionPositions, []int{0, 1, 1}) || len(source.queries) != 3 || scope.calls["Ada"] != 2 {
		t.Fatal("independent clause replaced directed criterion or lost an alias", got, source.queries, scope.calls, err)
	}
	if source.queries[0].MentionRelationshipToAuthor != "sister" || source.queries[0].MentionID != uuid.Nil {
		t.Fatal("directed clause was overwritten", source.queries[0])
	}
	for i, q := range source.queries[1:] {
		if q.MentionID != people[i].ID || q.MentionName != "Ada" || q.MentionRelationshipToAuthor != "" {
			t.Fatal("directed edge borrowed by independent Person", q)
		}
	}
	status := map[uuid.UUID][]string{}
	for _, item := range got.Items {
		checks := item.Candidate.MentionCriteria
		if len(checks) != 3 || checks[0].SelectionIndex != 0 || checks[1].SelectionIndex != 1 || checks[2].SelectionIndex != 2 {
			t.Fatal("clause positions lost", item)
		}
		status[item.Candidate.DocumentID] = []string{checks[0].Status, checks[1].Status, checks[2].Status}
	}
	for doc, want := range map[uuid.UUID][]string{
		depDoc: {"verified", "unknown", "unknown"}, namedDoc: {"unknown", "verified", "unknown"},
		bothDoc: {"verified", "unknown", "verified"}, reverseDoc: {"unknown", "verified", "unknown"},
	} {
		if !slices.Equal(status[doc], want) {
			t.Fatal("borrowed an edge or a named Person between clauses", doc, status[doc], want)
		}
	}
	scope.change = "Ada"
	scope.calls = map[string]int{}
	source.queries = nil
	stale, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 || len(source.queries) != 3 {
		t.Fatal("revoked alias survived final recheck", stale, err)
	}
	scope.change = ""
	scope.calls = map[string]int{}
	source.queries = nil
	source.failNamed = true
	failed, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceUnavailable) || len(failed.Items) != 0 || len(source.queries) != 2 {
		t.Fatal("failed independent Person source silently disappeared", failed, err)
	}
}
func TestAutomaticMixedDependentRefusesUnsupportedShapesBeforeRetrieval(t *testing.T) {
	person := ScopedPerson{ID: uuid.New(), Name: "Ada", MatchedBy: "first_name"}
	base := func() AutomaticCriteriaPlan {
		plan := authorRelativePlan()
		plan.Query = "letters mentioning the author's sister and mentioning Ada"
		plan.People = append(plan.People, AutomaticPersonCriterion{Role: "mentioned", Position: 1, Name: "Ada", NameStatus: "quoted", NamePeople: []ScopedPerson{person}, People: []ScopedPerson{person}})
		return plan
	}
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) {
			p.People[0], p.People[1] = p.People[1], p.People[0]
			p.People[0].Position = 0
			p.People[1].Position = 1
		},
		func(p *AutomaticCriteriaPlan) { p.People[1].DocumentDependent = true },
		func(p *AutomaticCriteriaPlan) {
			p.People = append(p.People, AutomaticPersonCriterion{Role: "mentioned", Position: 2, Name: "Ada", NameStatus: "quoted", NamePeople: []ScopedPerson{person}, People: []ScopedPerson{person}})
		},
		func(p *AutomaticCriteriaPlan) {
			p.People = append([]AutomaticPersonCriterion{{Role: "author", Name: "Writer", NameStatus: "quoted", People: []ScopedPerson{person}, NamePeople: []ScopedPerson{person}}}, p.People...)
			p.Query = "letters by Writer mentioning the author's sister and mentioning Ada"
		},
	} {
		plan := base()
		change(&plan)
		source := &mixedDependentSources{}
		stores := AutomaticTopicStores{People: &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ada": {person}}, calls: map[string]int{}}, Structured: StructuredWindowStores{Metadata: source}}
		result, err := stores.Load(context.Background(), uuid.New(), plan)
		if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(result.Items) != 0 || len(source.queries) != 0 {
			t.Fatal("unsupported dependent clause ran as partial search", result, err)
		}
	}
}
