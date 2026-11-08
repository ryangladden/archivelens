package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type automaticRelativeCandidates struct {
	ids     []uuid.UUID
	queries []StructuredCandidateQuery
}

func (s *automaticRelativeCandidates) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	s.queries = append(s.queries, q)
	return CandidateSelection[uuid.UUID]{Items: append([]uuid.UUID(nil), s.ids...)}, nil
}
func authorRelativePlan() AutomaticCriteriaPlan {
	return AutomaticCriteriaPlan{Query: "letters mentioning the author's sister", People: []AutomaticPersonCriterion{{
		Role: "mentioned", Position: 0, NameStatus: "absent", DocumentDependent: true,
		Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}},
	}}}
}
func TestAutomaticPlanPreservesQuotedAuthorDependentMentionWithoutInventingPerson(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{Mentioned: []PersonIntent{{RelationshipToAuthor: []string{"author's sister"}}}}
	service := Service{Parser: &parserStub{result: worker}, Persons: &personStub{}}
	store := &automaticPeopleStub{}
	plan, err := service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters mentioning the author's sister", store)
	if err != nil || len(plan.Unserved) != 0 || len(plan.People) != 1 || !plan.People[0].DocumentDependent ||
		len(plan.People[0].People) != 0 || len(plan.People[0].Relations) != 1 ||
		plan.People[0].Relations[0].Direction != "to_author" || plan.People[0].Relations[0].Status != "exact" ||
		len(store.nameCalls) != 0 || len(store.relationCalls) != 0 {
		t.Fatal("model phrase fabricated a Person or lost document-dependent direction", plan, err)
	}
}

func TestAutomaticAuthorRelativeOnlyChecksCurrentDirectedDocumentEvidence(t *testing.T) {
	author, mention, doc := uuid.New(), uuid.New(), uuid.New()
	correct := StructuredEvidence{DocumentID: doc, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: mention, Role: "mention"}},
		Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: mention, Scope: "to_author", Relationship: "sister"}}}
	fake := &automaticRelativeCandidates{ids: []uuid.UUID{doc}}
	evidence := automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: correct}}
	stores := AutomaticTopicStores{People: &automaticScopeStub{}, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{
		Metadata: fake, Evidence: evidence, Revalidator: windowRecheckStub{},
	}}
	plan := authorRelativePlan()
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || !slices.Equal(got.MentionPositions, []int{0}) ||
		got.Items[0].Candidate.MentionStatus != "verified" || got.Items[0].Candidate.AuthorStatus != "not_requested" ||
		len(got.Items[0].Candidate.MentionCriteria) != 1 || got.Items[0].Candidate.MentionCriteria[0].Status != "verified" ||
		got.Items[0].Excerpt != nil || len(fake.queries) != 1 || fake.queries[0].MentionRelationshipToAuthor != "sister" {
		t.Fatal("directed associated-author edge was dropped or invented a passage", got, err)
	}
	classPlan := authorRelativePlan()
	classPlan.Query = "letters mentioning the author's family"
	classPlan.People[0].Relations = []AutomaticRelationCriterion{{Raw: "author's family", Direction: "to_author", Value: "family", Status: "class"}}
	family, err := stores.Load(context.Background(), uuid.New(), classPlan)
	if err != nil || len(family.Items) != 1 || family.Items[0].Candidate.MentionStatus != "verified" || fake.queries[len(fake.queries)-1].RelationshipClassVersion != RelationshipClassVersion {
		t.Fatal("versioned family class omitted confirmed author-directed edge", family, err)
	}
	// A reverse edge from the same People is NOT evidence of the requested
	// direction, even when a stale/faulty source returns that document ID.
	reversed := correct
	reversed.Edges = []ConfirmedEdge{{FromPersonID: mention, ToPersonID: author, Scope: "to_author", Relationship: "sister"}}
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: reversed}}
	got, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || got.Items[0].Candidate.MentionStatus != "unknown" || got.Items[0].Candidate.MentionCriteria[0].Status != "unknown" {
		t.Fatal("reverse edge was verified", got, err)
	}
}
func TestAutomaticAuthorRelativeUnavailableLaneDoesNotBecomeDocumentMatch(t *testing.T) {
	stores, plan, classified, _, _, _ := automaticTopicFixture()
	stores.People = &automaticScopeStub{}
	stores.Structured.Metadata = automaticMentionOutage{}
	plan.People = authorRelativePlan().People
	plan.Query = "letters mentioning the author's sister about moving"
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || got.StructuredStatus != "partial" || got.MetadataStatus != "failed" || got.TaxonomyStatus != "ok" ||
		len(got.Items) != 2 || got.Items[0].Candidate.DocumentID != classified || got.Items[0].Candidate.MentionStatus != "unavailable" ||
		len(got.Items[0].Candidate.MentionCriteria) != 1 || got.Items[0].Candidate.MentionCriteria[0].Status != "unavailable" {
		t.Fatal("unavailable directed-edge source became a nonmatch or verified role", got, err)
	}
}

func TestAutomaticAuthorRelativeRefusesUnanchoredMixedOrDuplicatedClausesBeforeSQL(t *testing.T) {
	fake := &automaticRelativeCandidates{}
	stores := AutomaticTopicStores{People: &automaticScopeStub{}, Structured: StructuredWindowStores{Metadata: fake}}
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.Query = "letters about the author's sister" },
		func(p *AutomaticCriteriaPlan) { p.People[0].Name = "Ada"; p.People[0].NameStatus = "quoted" },
		func(p *AutomaticCriteriaPlan) { p.People[0].Relations[0].Direction = "to_user" },
		func(p *AutomaticCriteriaPlan) { p.People[0].Relations[0].Status = "proposed" },
		func(p *AutomaticCriteriaPlan) { p.People = append(p.People, p.People[0]); p.People[1].Position = 1 },
		func(p *AutomaticCriteriaPlan) { p.People[0].People = []ScopedPerson{{ID: uuid.New(), Name: "Guess"}} },
	} {
		plan := authorRelativePlan()
		plan.People = append([]AutomaticPersonCriterion(nil), plan.People...)
		plan.People[0].Relations = append([]AutomaticRelationCriterion(nil), plan.People[0].Relations...)
		change(&plan)
		if got, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got.Items) != 0 || len(fake.queries) != 0 {
			t.Fatal("unsupported author-dependent clause reached SQL as a weaker query", got, err)
		}
	}
}
