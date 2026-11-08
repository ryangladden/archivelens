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

func TestAutomaticPlanRetainsNamedAuthorRelativeAndAllPermittedNames(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{Mentioned: []PersonIntent{{Name: str("Family"), RelationshipToAuthor: []string{"author's sister"}}}}
	people := []ScopedPerson{{ID: uuid.New(), Name: "Bea One", MatchedBy: "private_alias"}, {ID: uuid.New(), Name: "Cy Two", MatchedBy: "last_name"}}
	store := &automaticPeopleStub{names: map[string]ScopedPeople{"Family": {People: people}}}
	service := Service{Parser: &parserStub{result: worker}, Persons: &personStub{}}
	plan, err := service.PlanAutomaticCriteria(context.Background(), uuid.New(), "letters mentioning Family, the author's sister", store)
	if err != nil || len(plan.Unserved) != 0 || len(plan.People) != 1 || !plan.People[0].DocumentDependent ||
		!slices.Equal(plan.People[0].NamePeople, people) || !slices.Equal(plan.People[0].People, people) ||
		store.nameCalls["Family"] != 2 || len(store.relationCalls) != 0 {
		t.Fatal("automatic planner lost permitted aliases or invented a relation-to-user scope", plan, err)
	}
}

func TestAutomaticNamedAuthorRelativePreservesPermittedAlternativesAndTheirOwnEdges(t *testing.T) {
	author, other, m, n, docM, docN, decoy := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	people := []ScopedPerson{{ID: m, Name: "M One", MatchedBy: "first_name"}, {ID: n, Name: "N Two", MatchedBy: "private_alias"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Family": people}, calls: map[string]int{}}
	docs := []StructuredEvidence{
		{DocumentID: docM, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: m, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: m, Scope: "to_author", Relationship: "sister"}}},
		{DocumentID: docN, People: []ConfirmedAssociation{{PersonID: other, Role: "author"}, {PersonID: n, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: other, ToPersonID: n, Scope: "to_author", Relationship: "sister"}}},
		{DocumentID: decoy, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: m, Role: "mention"}, {PersonID: other, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: other, Scope: "to_author", Relationship: "sister"}}},
	}
	evidence := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range docs {
		evidence[doc.DocumentID] = doc
	}
	source := &automaticTwoRoleSource{docs: docs}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source,
		Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := authorRelativePlan()
	plan.Query = "letters mentioning Family, the author's sister"
	plan.People[0].Name, plan.People[0].NameStatus, plan.People[0].NamePeople, plan.People[0].People = "Family", "quoted", people, people
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 3 || !slices.Equal(got.MentionPositions, []int{0, 0}) ||
		len(source.queries) != 2 || scope.calls["Family"] != 2 {
		t.Fatal("permitted named alternatives were truncated or not rechecked", got, err, scope.calls)
	}
	for i, q := range source.queries {
		if q.MentionID != people[i].ID || q.MentionName != "Family" || q.MentionRelationshipToAuthor != "sister" {
			t.Fatal("private alias paired with the wrong directed relationship", q)
		}
	}
	status := map[uuid.UUID]string{}
	for _, item := range got.Items {
		status[item.Candidate.DocumentID] = item.Candidate.MentionStatus
	}
	if status[docM] != "verified" || status[docN] != "verified" || status[decoy] != "unknown" {
		t.Fatal("borrowed the edge of another mentioned Person", status)
	}
	scope.change = "Family"
	scope.calls = map[string]int{"Family": 1} // first read now observes revocation
	source.queries = nil
	changed, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(changed.Items) != 0 || len(source.queries) != 0 {
		t.Fatal("changed alias/permission scope reached retrieval", changed, err)
	}
	scope.calls = map[string]int{} // revocation observed after the candidate source ran
	changed, err = stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(changed.Items) != 0 || len(source.queries) != 2 {
		t.Fatal("changed alias/permission scope survived the post-retrieval check", changed, err)
	}
}

func TestAutomaticNamedRelativeWithOneSelectedAuthorKeepsEveryMentionAndItsOwnEdge(t *testing.T) {
	author, other, m, n, unrelated, good, wrongAuthor, wrongMention := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	authors := []ScopedPerson{{ID: author, Name: "Writer One", MatchedBy: "private_alias"}}
	mentions := []ScopedPerson{{ID: m, Name: "M One", MatchedBy: "private_alias"}, {ID: n, Name: "N Two", MatchedBy: "first_name"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Writer": authors, "Family": mentions}, calls: map[string]int{}}
	docs := []StructuredEvidence{
		{DocumentID: good, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: m, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: m, Scope: "to_author", Relationship: "sister"}}},
		{DocumentID: wrongAuthor, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: other, Role: "author"}, {PersonID: n, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: other, ToPersonID: n, Scope: "to_author", Relationship: "sister"}}},
		{DocumentID: wrongMention, People: []ConfirmedAssociation{{PersonID: author, Role: "author"}, {PersonID: m, Role: "mention"}, {PersonID: unrelated, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: author, ToPersonID: unrelated, Scope: "to_author", Relationship: "sister"}}},
	}
	byDoc := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range docs {
		byDoc[doc.DocumentID] = doc
	}
	source := &automaticTwoRoleSource{docs: docs}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source,
		Evidence: automaticRoleEvidence{byDoc: byDoc}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := AutomaticCriteriaPlan{Query: "letters by Writer mentioning Family, the author's sister", People: []AutomaticPersonCriterion{
		{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: authors, People: authors},
		{Role: "mentioned", Name: "Family", NameStatus: "quoted", NamePeople: mentions, People: mentions, DocumentDependent: true,
			Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}}},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 3 || !slices.Equal(got.MentionPositions, []int{0, 0}) ||
		len(source.queries) != 2 || scope.calls["Writer"] != 2 || scope.calls["Family"] != 2 {
		t.Fatal("selected author or named mention alternatives were lost", got, err, scope.calls)
	}
	for i, q := range source.queries {
		if q.AuthorID != author || q.AuthorName != "Writer" || q.MentionID != mentions[i].ID || q.MentionRelationshipToAuthor != "sister" {
			t.Fatal("mentioned alias was not paired with the same selected author", q)
		}
	}
	statuses := map[uuid.UUID][2]string{}
	for _, item := range got.Items {
		statuses[item.Candidate.DocumentID] = [2]string{item.Candidate.AuthorStatus, item.Candidate.MentionStatus}
	}
	if statuses[good] != [2]string{"verified", "verified"} || statuses[wrongAuthor] != [2]string{"verified", "unknown"} || statuses[wrongMention] != [2]string{"verified", "unknown"} {
		t.Fatal("borrowed edge from a different author or mention", statuses)
	}
	scope.change = "Writer"
	scope.calls = map[string]int{}
	source.queries = nil
	changed, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(changed.Items) != 0 || len(source.queries) != 2 {
		t.Fatal("revoked author survived the post-retrieval scope check", changed, err)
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
func TestAutomaticNamedAuthorRelativeRejectsLoosePhrasesAndUnsupportedCrossProducts(t *testing.T) {
	person := ScopedPerson{ID: uuid.New(), Name: "Ada One", MatchedBy: "first_name"}
	people := []ScopedPerson{person}
	base := func() AutomaticCriteriaPlan {
		p := authorRelativePlan()
		p.Query = "letters mentioning Ada, the author's sister"
		p.People[0].Name, p.People[0].NameStatus, p.People[0].NamePeople, p.People[0].People = "Ada", "quoted", people, people
		return p
	}
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.Query = "letters mentioning Ada and the author's sister" },
		func(p *AutomaticCriteriaPlan) { p.Query = "letters mentioning Ada and mentioning the author's sister" },
		func(p *AutomaticCriteriaPlan) { p.Query = "letters mentioning the author's sister, mentioning Ada" },
		func(p *AutomaticCriteriaPlan) {
			p.People[0].Relations = append(p.People[0].Relations, p.People[0].Relations[0])
		},
		func(p *AutomaticCriteriaPlan) { // 5 × 5 pair sources exceed the explicit bound
			authors := []ScopedPerson{}
			for i := 0; i < 5; i++ {
				authors = append(authors, ScopedPerson{ID: uuid.New(), Name: "Writer", MatchedBy: "private_alias"})
				if i < 4 {
					p.People[0].People = append(p.People[0].People, ScopedPerson{ID: uuid.New(), Name: "Ada", MatchedBy: "first_name"})
				}
			}
			p.People[0].NamePeople = p.People[0].People
			p.People = append([]AutomaticPersonCriterion{{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: authors, People: authors}}, p.People...)
			p.Query = "letters by Writer mentioning Ada, the author's sister"
		},
		func(p *AutomaticCriteriaPlan) { p.People[0].People = nil },
		func(p *AutomaticCriteriaPlan) { // never silently truncate thirteen permitted name alternatives
			for len(p.People[0].People) < 13 {
				p.People[0].People = append(p.People[0].People, ScopedPerson{ID: uuid.New(), Name: "Ada Two"})
			}
			p.People[0].NamePeople = p.People[0].People
		},
	} {
		plan := base()
		change(&plan)
		source := &automaticRelativeCandidates{}
		stores := AutomaticTopicStores{People: &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ada": people, "Writer": people}, calls: map[string]int{}}, Structured: StructuredWindowStores{Metadata: source}}
		got, err := stores.Load(context.Background(), uuid.New(), plan)
		if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got.Items) != 0 || len(source.queries) != 0 {
			t.Fatal("ambiguous or incomplete named edge was searched", got, err)
		}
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
