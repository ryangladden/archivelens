package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type automaticScopeStub struct {
	names, relationships         []ScopedPerson
	nameCalls, relationshipCalls int
	changeOnSecond               bool
}

func (s *automaticScopeStub) ByName(_ context.Context, _ uuid.UUID, _ string) (ScopedPeople, error) {
	s.nameCalls++
	if s.changeOnSecond && s.nameCalls == 2 {
		return ScopedPeople{People: []ScopedPerson{}}, nil
	}
	return ScopedPeople{People: s.names}, nil
}
func (s *automaticScopeStub) ByUserRelationship(_ context.Context, _ uuid.UUID, _ string) (ScopedPeople, error) {
	s.relationshipCalls++
	return ScopedPeople{People: s.relationships}, nil
}

type automaticRoleCandidates struct {
	byPerson map[uuid.UUID]uuid.UUID
	calls    int
}

func (s *automaticRoleCandidates) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	s.calls++
	id := q.AuthorID
	if id == uuid.Nil {
		id = q.MentionID
	}
	if id == uuid.Nil || s.byPerson[id] == uuid.Nil {
		return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
	}
	return CandidateSelection[uuid.UUID]{Items: []uuid.UUID{s.byPerson[id]}}, nil
}

type automaticRoleEvidence struct {
	byDoc map[uuid.UUID]StructuredEvidence
}

func (s automaticRoleEvidence) LoadStructuredEvidence(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]StructuredEvidence, error) {
	out := make([]StructuredEvidence, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.byDoc[id])
	}
	return out, nil
}

func TestAutomaticSingleRoleUsesAllPermittedAliasAlternativesAndRechecksScope(t *testing.T) {
	first, second, firstDoc, secondDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	people := []ScopedPerson{{ID: first, Name: "William One", MatchedBy: "first_name"}, {ID: second, Name: "Ada Second", MatchedBy: "private_alias"}}
	scope := &automaticScopeStub{names: people}
	candidate := &automaticRoleCandidates{byPerson: map[uuid.UUID]uuid.UUID{first: firstDoc, second: secondDoc}}
	stores := AutomaticTopicStores{Structured: StructuredWindowStores{Metadata: candidate,
		Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
			firstDoc:  {DocumentID: firstDoc, People: []ConfirmedAssociation{{PersonID: first, Role: "author"}}},
			secondDoc: {DocumentID: secondDoc, People: []ConfirmedAssociation{{PersonID: second, Role: "author"}}},
		}}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}, People: scope, SpanRanges: automaticRangeStub{}}
	plan := AutomaticCriteriaPlan{Query: "letters by William", People: []AutomaticPersonCriterion{{Role: "author", Name: "William", NameStatus: "quoted", NamePeople: people, People: people}}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 2 || candidate.calls != 2 || scope.nameCalls != 2 ||
		got.Items[0].Candidate.AuthorStatus != "verified" || got.Items[1].Candidate.AuthorStatus != "verified" ||
		got.Items[0].Excerpt != nil || got.Items[1].Excerpt != nil {
		t.Fatal("exact alias/name OR lost one permitted Person or invented a passage", err, got, "candidate calls", candidate.calls, "scope calls", scope.nameCalls)
	}
	stores.Structured.Persons = windowPersonStub{allowed: false}
	if got, err = stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(got.Items) != 0 {
		t.Fatal("revoked selected Person authorization escaped as partial results", err, got)
	}
	stores.Structured.Persons = windowPersonStub{allowed: true}
	scope.nameCalls = 0
	scope.changeOnSecond = true
	if got, err = stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(got.Items) != 0 {
		t.Fatal("changed Person scope disclosed partial internal results", err, got)
	}
	// The structured reader cannot serve 13 independent alternatives. A full
	// automatic plan must fail before reading even one of them.
	for i := 0; i < 11; i++ {
		plan.People[0].People = append(plan.People[0].People, ScopedPerson{ID: uuid.New(), Name: "Later"})
	}
	candidate.calls = 0
	scope.nameCalls = 0
	if got, err = stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || candidate.calls != 0 || scope.nameCalls != 0 || len(got.Items) != 0 {
		t.Fatal("overlarge permission scope was truncated", err, got)
	}
}

func TestAutomaticSingleMentionRelationshipUsesDocumentSpecificMention(t *testing.T) {
	person, doc := uuid.New(), uuid.New()
	p := ScopedPerson{ID: person, Name: "Pat Smith", MatchedBy: "direct_relationship"}
	scope := &automaticScopeStub{relationships: []ScopedPerson{p}}
	candidate := &automaticRoleCandidates{byPerson: map[uuid.UUID]uuid.UUID{person: doc}}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{
		Metadata: candidate, Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
			doc: {DocumentID: doc, People: []ConfirmedAssociation{{PersonID: person, Role: "mention"}},
				Edges: []ConfirmedEdge{{ToPersonID: person, Relationship: "sister", Scope: "to_user_direct"}}},
		}}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := AutomaticCriteriaPlan{Query: "mentioning my sister", People: []AutomaticPersonCriterion{{
		Role: "mentioned", NameStatus: "absent", People: []ScopedPerson{p}, Relations: []AutomaticRelationCriterion{{
			Direction: "to_user", Value: "sister", Status: "exact", People: []ScopedPerson{p},
		}},
	}}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 1 || got.Items[0].Candidate.MentionStatus != "verified" ||
		got.Items[0].Candidate.AuthorStatus != "not_requested" || got.Items[0].Excerpt != nil ||
		scope.relationshipCalls != 2 || candidate.calls != 1 {
		t.Fatal("mentioned relationship was dropped, reversed or invented an author", err, got)
	}
}

func TestAutomaticSingleRoleRejectsUnservedPersonShapesBeforeRetrieval(t *testing.T) {
	p := ScopedPerson{ID: uuid.New(), Name: "Pat", MatchedBy: "direct_relationship"}
	scope := &automaticScopeStub{relationships: []ScopedPerson{p}}
	candidate := &automaticRoleCandidates{byPerson: map[uuid.UUID]uuid.UUID{p.ID: uuid.New()}}
	stores := AutomaticTopicStores{People: scope, Structured: StructuredWindowStores{Metadata: candidate}}
	base := AutomaticCriteriaPlan{Query: "a letter from my sister", People: []AutomaticPersonCriterion{{Role: "author", NameStatus: "absent", People: []ScopedPerson{p}, Relations: []AutomaticRelationCriterion{{Direction: "to_user", Value: "sister", Status: "exact", People: []ScopedPerson{p}}}}}}
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(plan *AutomaticCriteriaPlan) { plan.People = append(plan.People, plan.People[0]) },
		func(plan *AutomaticCriteriaPlan) { plan.People[0].Relations[0].Direction = "to_author" },
		func(plan *AutomaticCriteriaPlan) { plan.People[0].DocumentDependent = true },
		func(plan *AutomaticCriteriaPlan) { plan.People[0].NameStatus = "unanchored" },
		func(plan *AutomaticCriteriaPlan) { plan.ScopeLimited = true },
	} {
		plan := base
		plan.People = append([]AutomaticPersonCriterion(nil), base.People...)
		plan.People[0].Relations = append([]AutomaticRelationCriterion(nil), base.People[0].Relations...)
		change(&plan)
		if out, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(out.Items) != 0 || candidate.calls != 0 || scope.relationshipCalls != 0 {
			t.Fatal("unserved role was silently searched as a subset", err, out)
		}
	}
}
