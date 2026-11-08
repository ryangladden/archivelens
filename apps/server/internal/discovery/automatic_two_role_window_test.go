package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type automaticTwoScopes struct {
	byName map[string][]ScopedPerson
	calls  map[string]int
	change string
}

func (s *automaticTwoScopes) ByName(_ context.Context, _ uuid.UUID, name string) (ScopedPeople, error) {
	s.calls[name]++
	if s.change == name && s.calls[name] == 2 {
		return ScopedPeople{People: []ScopedPerson{}}, nil
	}
	return ScopedPeople{People: s.byName[name]}, nil
}
func (*automaticTwoScopes) ByUserRelationship(context.Context, uuid.UUID, string) (ScopedPeople, error) {
	return ScopedPeople{}, ErrInvalidAutomaticPeople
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
