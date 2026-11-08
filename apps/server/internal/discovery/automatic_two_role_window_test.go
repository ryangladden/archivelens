package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type automaticTwoScopes struct {
	byName     map[string][]ScopedPerson
	byRelation map[string][]ScopedPerson
	calls      map[string]int
	change     string
}

func (s *automaticTwoScopes) ByName(_ context.Context, _ uuid.UUID, name string) (ScopedPeople, error) {
	s.calls[name]++
	if s.change == name && s.calls[name] == 2 {
		return ScopedPeople{People: []ScopedPerson{}}, nil
	}
	return ScopedPeople{People: s.byName[name]}, nil
}
func (s *automaticTwoScopes) ByUserRelationship(_ context.Context, _ uuid.UUID, term string) (ScopedPeople, error) {
	s.calls[term]++
	return ScopedPeople{People: s.byRelation[term]}, nil
}

type automaticTwoRoleSource struct {
	docs    []StructuredEvidence
	queries []StructuredCandidateQuery
}

func (s *automaticTwoRoleSource) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	s.queries = append(s.queries, q)
	out := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}}
	for _, doc := range s.docs {
		for _, person := range doc.People {
			if person.Role == "author" && person.PersonID == q.AuthorID || person.Role == "mention" && person.PersonID == q.MentionID {
				if !slices.Contains(out.Items, doc.DocumentID) {
					out.Items = append(out.Items, doc.DocumentID)
				}
			}
		}
	}
	return out, nil
}

func TestAutomaticTwoRolesPreserveEveryScopedAlternativeAndBothExplanations(t *testing.T) {
	a, b, m, n := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	both, others, authorOnly, mentionOnly := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	authorPeople := []ScopedPerson{{ID: a, Name: "Ann One", MatchedBy: "first_name"}, {ID: b, Name: "Bea Two", MatchedBy: "private_alias"}}
	mentionPeople := []ScopedPerson{{ID: m, Name: "Bob One", MatchedBy: "first_name"}, {ID: n, Name: "Nora Two", MatchedBy: "private_alias"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ann": authorPeople, "Bob": mentionPeople}, calls: map[string]int{}}
	source := &automaticTwoRoleSource{docs: []StructuredEvidence{
		{DocumentID: both, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: m, Role: "mention"}}},
		{DocumentID: others, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}, {PersonID: n, Role: "mention"}}},
		{DocumentID: authorOnly, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}}},
		{DocumentID: mentionOnly, People: []ConfirmedAssociation{{PersonID: n, Role: "mention"}}},
	}}
	evidence := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range source.docs {
		evidence[doc.DocumentID] = doc
	}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{
		Metadata: source, Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true},
	}}
	plan := AutomaticCriteriaPlan{Query: "letters by Ann mentioning Bob", People: []AutomaticPersonCriterion{
		{Role: "author", Name: "Ann", NameStatus: "quoted", NamePeople: authorPeople, People: authorPeople},
		{Role: "mentioned", Position: 0, Name: "Bob", NameStatus: "quoted", NamePeople: mentionPeople, People: mentionPeople},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 4 || len(source.queries) != 3 || scope.calls["Ann"] != 2 || scope.calls["Bob"] != 2 {
		t.Fatal("two-role query dropped a bounded Person source", err, got, source.queries, scope.calls)
	}
	status := map[uuid.UUID][2]string{}
	for _, item := range got.Items {
		status[item.Candidate.DocumentID] = [2]string{item.Candidate.AuthorStatus, item.Candidate.MentionStatus}
	}
	if status[both] != [2]string{"verified", "verified"} || status[others] != [2]string{"verified", "verified"} ||
		status[authorOnly] != [2]string{"verified", "unknown"} || status[mentionOnly] != [2]string{"unknown", "verified"} {
		t.Fatal("cross-role or private alias evidence was borrowed between documents", status)
	}
	scope.calls = map[string]int{}
	scope.change = "Bob"
	if got, err = stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(got.Items) != 0 {
		t.Fatal("changed mentioned scope disclosed the unchanged author half", err, got)
	}
}

func TestAutomaticSeveralMentionClausesKeepEachNameAndRelationship(t *testing.T) {
	a, b, m, n, c := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	x, y, z := uuid.New(), uuid.New(), uuid.New()
	authors := []ScopedPerson{{ID: a, Name: "Ann A", MatchedBy: "first_name"}, {ID: b, Name: "Bea B", MatchedBy: "private_alias"}}
	bob := []ScopedPerson{{ID: m, Name: "Bob M", MatchedBy: "first_name"}, {ID: n, Name: "Nora N", MatchedBy: "private_alias"}}
	cal := []ScopedPerson{{ID: c, Name: "Cal C", MatchedBy: "first_name"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ann": authors, "Bob": bob, "Cal": cal}, byRelation: map[string][]ScopedPerson{"sister": bob}, calls: map[string]int{}}
	source := &automaticTwoRoleSource{docs: []StructuredEvidence{
		{DocumentID: x, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: m, Role: "mention"}}, Edges: []ConfirmedEdge{{Scope: "to_user_direct", ToPersonID: m, Relationship: "sister"}}},
		{DocumentID: y, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}, {PersonID: n, Role: "mention"}}, Edges: []ConfirmedEdge{{Scope: "to_user_direct", ToPersonID: n, Relationship: "sister"}}},
		{DocumentID: z, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}, {PersonID: c, Role: "mention"}}},
	}}
	evidence := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range source.docs {
		evidence[doc.DocumentID] = doc
	}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source,
		Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := AutomaticCriteriaPlan{Query: "letters by Ann mentioning Bob and mentioning Cal", People: []AutomaticPersonCriterion{
		{Role: "author", Name: "Ann", NameStatus: "quoted", NamePeople: authors, People: authors},
		{Role: "mentioned", Name: "Bob", NameStatus: "quoted", NamePeople: bob, People: bob,
			Relations: []AutomaticRelationCriterion{{Direction: "to_user", Status: "exact", Value: "sister", People: bob}}},
		{Role: "mentioned", Position: 1, Name: "Cal", NameStatus: "quoted", NamePeople: cal, People: cal},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 3 || !slices.Equal(got.MentionPositions, []int{0, 0, 1}) || len(source.queries) != 4 || scope.calls["Ann"] != 2 || scope.calls["Bob"] != 2 || scope.calls["Cal"] != 2 || scope.calls["sister"] != 2 {
		t.Fatal("one requested mention was lost or not rechecked", err, got, source.queries, scope.calls)
	}
	for _, q := range source.queries {
		if q.MentionID == c && (q.MentionRelationshipToUser != "" || len(q.MentionRelationshipsToUser) != 0) {
			t.Fatal("first mentioned Person's private relationship was borrowed by the next", q)
		}
	}
	for _, item := range got.Items {
		checks := item.Candidate.MentionCriteria
		if len(checks) != 3 {
			t.Fatal("positional mention checks were lost", item)
		}
		want := map[uuid.UUID]int{x: 0, y: 1, z: 2}[item.Candidate.DocumentID]
		for i, check := range checks {
			status := "unknown"
			if i == want {
				status = "verified"
			}
			if check.SelectionIndex != i || check.Status != status {
				t.Fatal("one mentioned clause borrowed another's Person evidence", item)
			}
		}
		if item.Candidate.DocumentID == z && (item.Candidate.MentionStatus != "verified" || item.Candidate.AuthorStatus != "verified") {
			t.Fatal("second mentioned clause was not verified on its own document", item)
		}
	}
	plan.People[2].Position = 2
	source.queries = nil
	scope.calls = map[string]int{}
	if rejected, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(rejected.Items) != 0 || len(source.queries) != 0 || len(scope.calls) != 0 {
		t.Fatal("a missing mentioned position was silently searched", rejected, err)
	}
}

func TestAutomaticDistinctMentionClausesMayShareOnePermittedPersonWithoutExtraRoleCredit(t *testing.T) {
	person, doc := uuid.New(), uuid.New()
	bob := []ScopedPerson{{ID: person, Name: "Bob Smith", MatchedBy: "first_name"}}
	family := []ScopedPerson{{ID: person, Name: "Bob Smith", MatchedBy: "private_alias"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Bob": bob, "Family": family}, calls: map[string]int{}}
	source := &automaticTwoRoleSource{docs: []StructuredEvidence{{DocumentID: doc, People: []ConfirmedAssociation{{PersonID: person, Role: "mention"}}}}}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{
		Metadata: source, Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: source.docs[0]}},
		Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true},
	}}
	plan := AutomaticCriteriaPlan{Query: "mentioning Bob and mentioning Family", People: []AutomaticPersonCriterion{
		{Role: "mentioned", Name: "Bob", NameStatus: "quoted", NamePeople: bob, People: bob},
		{Role: "mentioned", Position: 1, Name: "Family", NameStatus: "quoted", NamePeople: family, People: family},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || len(source.queries) != 2 || got.Items[0].Candidate.MentionMatches != 1 ||
		!slices.Equal(got.MentionPositions, []int{0, 1}) || len(got.Items[0].Candidate.MentionCriteria) != 2 ||
		got.Items[0].Candidate.MentionCriteria[0].Status != "verified" || got.Items[0].Candidate.MentionCriteria[1].Status != "verified" ||
		len(got.DocumentCriteria) != 1 || len(got.DocumentCriteria[0].Checks) != 2 ||
		got.DocumentCriteria[0].Checks[0].Status != "verified" || got.DocumentCriteria[0].Checks[1].Status != "verified" {
		t.Fatal("distinct exact private alias did not retain both clauses without double-counting the Person", err, got)
	}
	scope.calls = map[string]int{}
	scope.change = "Family"
	if changed, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(changed.Items) != 0 || len(changed.DocumentCriteria) != 0 {
		t.Fatal("revoked second alias disclosed first clause's result", changed, err)
	}
	scope.change = ""
	scope.calls = map[string]int{}
	source.queries = nil
	plan.People[1].Name = "Bob"
	plan.People[1].NamePeople = bob
	plan.People[1].People = bob
	plan.Query = "mentioning Bob and mentioning Bob"
	if same, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(same.Items) != 0 || len(source.queries) != 0 {
		t.Fatal("an exact duplicate selection inflated clause coverage", same, err)
	}
}

type automaticMentionOutage struct{}

func (automaticMentionOutage) FindStructuredCandidates(context.Context, uuid.UUID, StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
}

func TestAutomaticSeveralMentionCriteriaKeepUnknownAndUnavailableDistinctOnANNOnly(t *testing.T) {
	stores, plan, _, semantic, _, _ := automaticTopicFixture()
	bob := []ScopedPerson{{ID: uuid.New(), Name: "Bob", MatchedBy: "first_name"}}
	cal := []ScopedPerson{{ID: uuid.New(), Name: "Cal", MatchedBy: "first_name"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Bob": bob, "Cal": cal}, calls: map[string]int{}}
	stores.People = scope
	stores.Structured.Persons = windowPersonStub{allowed: true}
	stores.Structured.Metadata = &automaticTwoRoleSource{}
	plan.Query = "mentioning Bob and mentioning Cal about moving"
	plan.Emotions = nil
	plan.People = []AutomaticPersonCriterion{
		{Role: "mentioned", Name: "Bob", NameStatus: "quoted", NamePeople: bob, People: bob},
		{Role: "mentioned", Position: 1, Name: "Cal", NameStatus: "quoted", NamePeople: cal, People: cal},
	}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || !slices.Equal(got.MentionPositions, []int{0, 1}) || got.Items[0].Candidate.DocumentID != semantic ||
		got.Items[0].Candidate.MentionStatus != "not_checked" || len(got.Items[0].Candidate.MentionCriteria) != 2 ||
		len(got.DocumentCriteria) != 1 || len(got.DocumentCriteria[0].Checks) != 3 ||
		got.DocumentCriteria[0].Checks[0].Status != "not_checked" || got.DocumentCriteria[0].Checks[1].Status != "not_checked" ||
		got.DocumentCriteria[0].Checks[2].Status != "unverified" {
		t.Fatal("ANN-only document borrowed checked Person evidence", err, got)
	}
	for _, check := range got.Items[0].Candidate.MentionCriteria {
		if check.Status != "not_checked" {
			t.Fatal("ANN-only mention was treated as a nonmatch", check)
		}
	}
	stores.Structured.Metadata = automaticMentionOutage{}
	got, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || got.MetadataStatus != "failed" || got.Items[0].Candidate.MentionStatus != "unavailable" || len(got.Items[0].Candidate.MentionCriteria) != 2 ||
		len(got.DocumentCriteria) != 1 || got.DocumentCriteria[0].Checks[0].Status != "unavailable" || got.DocumentCriteria[0].Checks[1].Status != "unavailable" {
		t.Fatal("metadata outage was lost in ANN-only mention status", err, got)
	}
	for _, check := range got.Items[0].Candidate.MentionCriteria {
		if check.Status != "unavailable" {
			t.Fatal("failed mention lane became not_checked or a negative", check)
		}
	}
}

func TestAutomaticAggregateMentionCapFailsBeforeAnyScopeOrCandidateRead(t *testing.T) {
	makePeople := func(count int) []ScopedPerson {
		out := make([]ScopedPerson, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, ScopedPerson{ID: uuid.New(), Name: "Scoped", MatchedBy: "private_alias"})
		}
		return out
	}
	first, second := makePeople(6), makePeople(7)
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Bob": first, "Cal": second}, calls: map[string]int{}}
	source := &automaticTwoRoleSource{}
	stores := AutomaticTopicStores{People: scope, Structured: StructuredWindowStores{Metadata: source}}
	plan := AutomaticCriteriaPlan{Query: "mentioning Bob and mentioning Cal", People: []AutomaticPersonCriterion{
		{Role: "mentioned", Name: "Bob", NameStatus: "quoted", NamePeople: first, People: first},
		{Role: "mentioned", Position: 1, Name: "Cal", NameStatus: "quoted", NamePeople: second, People: second},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got.Items) != 0 || len(scope.calls) != 0 || len(source.queries) != 0 {
		t.Fatal("thirteenth permitted mentioned Person was silently truncated", err, got)
	}
}

func TestStructuredAlternativesMayReusePersonAcrossDifferentRoles(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: a, AuthorName: "A", MentionID: b, MentionName: "B"}
	authorAlt := first
	authorAlt.AuthorID, authorAlt.AuthorName = b, "B"
	mentionAlt := first
	mentionAlt.MentionID, mentionAlt.MentionName = a, "A"
	if err := validateMentionAlternatives(StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{authorAlt}, MentionAlternatives: []StructuredCandidateQuery{mentionAlt}}); err != nil {
		t.Fatal("one Person can be an author alternative and a different-role mention", err)
	}
}
