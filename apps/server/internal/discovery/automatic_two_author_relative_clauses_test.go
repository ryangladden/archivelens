package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func twoAuthorRelativeClauses() AutomaticCriteriaPlan {
	p := authorRelativePlan()
	p.Query = "letters mentioning the author's sister and mentioning the author's brother"
	p.People = append(p.People, AutomaticPersonCriterion{Role: "mentioned", Position: 1, NameStatus: "absent", DocumentDependent: true,
		Relations: []AutomaticRelationCriterion{{Raw: "author's brother", Direction: "to_author", Value: "brother", Status: "exact"}}})
	return p
}
func TestAutomaticTwoUnnamedAuthorRelativeClausesKeepIndependentDirectedEvidence(t *testing.T) {
	author, sister, brother, sisDoc, broDoc, bothDoc, reverseDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	source := &automaticRelativeCandidates{ids: []uuid.UUID{sisDoc, broDoc, bothDoc, reverseDoc}}
	evidence := map[uuid.UUID]StructuredEvidence{
		sisDoc:     {DocumentID: sisDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: sister, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: sister, Scope: "to_author", Relationship: "sister"}}},
		broDoc:     {DocumentID: broDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: brother, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: brother, Scope: "to_author", Relationship: "brother"}}},
		bothDoc:    {DocumentID: bothDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: sister, Role: "mention"}, {PersonID: brother, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: sister, Scope: "to_author", Relationship: "sister"}, {FromPersonID: author, ToPersonID: brother, Scope: "to_author", Relationship: "brother"}}},
		reverseDoc: {DocumentID: reverseDoc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: sister, Role: "mention"}, {PersonID: brother, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: sister, ToPersonID: author, Scope: "to_author", Relationship: "sister"}, {FromPersonID: author, ToPersonID: brother, Scope: "to_author", Relationship: "brother"}}},
	}
	stores := AutomaticTopicStores{People: &automaticScopeStub{}, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source, Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}}}
	got, err := stores.Load(context.Background(), uuid.New(), twoAuthorRelativeClauses())
	if err != nil || len(got.Items) != 4 || !slices.Equal(got.MentionPositions, []int{0, 1}) || len(source.queries) != 2 ||
		source.queries[0].MentionRelationshipToAuthor != "sister" || source.queries[1].MentionRelationshipToAuthor != "brother" {
		t.Fatal("two directed clauses were merged or lost", got, source.queries, err)
	}
	statuses := map[uuid.UUID][]string{}
	for _, item := range got.Items {
		checks := item.Candidate.MentionCriteria
		if len(checks) != 2 || checks[0].SelectionIndex != 0 || checks[1].SelectionIndex != 1 {
			t.Fatal("positional directed status missing", item)
		}
		statuses[item.Candidate.DocumentID] = []string{checks[0].Status, checks[1].Status}
	}
	for doc, want := range map[uuid.UUID][]string{
		sisDoc: {"verified", "unknown"}, broDoc: {"unknown", "verified"}, bothDoc: {"verified", "verified"}, reverseDoc: {"unknown", "verified"},
	} {
		if !slices.Equal(statuses[doc], want) {
			t.Fatal("borrowed directed edge between clauses or documents", doc, statuses[doc], want)
		}
	}
}
func TestAutomaticTwoUnnamedAuthorRelativeClausesRejectDuplicatesAndUnsupportedShapesBeforeSQL(t *testing.T) {
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.People[1].Relations = p.People[0].Relations },
		func(p *AutomaticCriteriaPlan) {
			p.Query = "letters mentioning the author's sister and the author's brother"
		},
		func(p *AutomaticCriteriaPlan) { p.People[1].Position = 2 },
		func(p *AutomaticCriteriaPlan) { p.People[1].Name = "Ada"; p.People[1].NameStatus = "quoted" },
		func(p *AutomaticCriteriaPlan) { p.People = append(p.People, p.People[1]); p.People[2].Position = 2 },
	} {
		plan := twoAuthorRelativeClauses()
		change(&plan)
		source := &automaticRelativeCandidates{}
		result, err := (AutomaticTopicStores{People: &automaticScopeStub{}, Structured: StructuredWindowStores{Metadata: source}}).Load(context.Background(), uuid.New(), plan)
		if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(result.Items) != 0 || len(source.queries) != 0 {
			t.Fatal("duplicate or unanchored dependent clause entered retrieval", result, err, source.queries)
		}
	}
}
