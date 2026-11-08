package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type automaticPairSource struct {
	buckets map[roleKey][]uuid.UUID
	seen    []roleKey
	fail    roleKey
}

func (s *automaticPairSource) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	key := roleKey{q.AuthorID, q.MentionID}
	s.seen = append(s.seen, key)
	if key == s.fail {
		return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
	}
	return CandidateSelection[uuid.UUID]{Items: append([]uuid.UUID(nil), s.buckets[key]...)}, nil
}
func TestAutomaticNamedAuthorRelativeReadsEveryBoundedPairAndChecksEachEdge(t *testing.T) {
	a, b, m, n, good, other, wrong := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	authors := []ScopedPerson{{ID: a, Name: "A Writer", MatchedBy: "first_name"}, {ID: b, Name: "B Writer", MatchedBy: "private_alias"}}
	mentions := []ScopedPerson{{ID: m, Name: "M Family", MatchedBy: "first_name"}, {ID: n, Name: "N Family", MatchedBy: "private_alias"}}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Writer": authors, "Family": mentions}, calls: map[string]int{}}
	source := &automaticPairSource{buckets: map[roleKey][]uuid.UUID{
		{a, m}: {other}, {b, m}: {wrong}, {a, n}: {wrong}, {b, n}: {good},
	}}
	evidence := map[uuid.UUID]StructuredEvidence{
		good:  {DocumentID: good, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}, {PersonID: n, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: b, ToPersonID: n, Scope: "to_author", Relationship: "sister"}}},
		other: {DocumentID: other, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: m, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: a, ToPersonID: m, Scope: "to_author", Relationship: "sister"}}},
		wrong: {DocumentID: wrong, People: []ConfirmedAssociation{{PersonID: b, Role: "author"}, {PersonID: a, Role: "author"}, {PersonID: m, Role: "mention"}, {PersonID: n, Role: "mention"}}, Edges: []ConfirmedEdge{{FromPersonID: m, ToPersonID: a, Scope: "to_author", Relationship: "sister"}}},
	}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source,
		Evidence: automaticRoleEvidence{byDoc: evidence}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := AutomaticCriteriaPlan{Query: "letters by Writer mentioning Family, the author's sister", People: []AutomaticPersonCriterion{
		{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: authors, People: authors},
		{Role: "mentioned", Name: "Family", NameStatus: "quoted", DocumentDependent: true, NamePeople: mentions, People: mentions, Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}}},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(source.seen) != 4 || len(got.Items) != 3 || !slices.Equal(got.MentionPositions, []int{0, 0}) || scope.calls["Writer"] != 2 || scope.calls["Family"] != 2 {
		t.Fatal("a selected author/mention pair was lost", got, source.seen, scope.calls, err)
	}
	for _, pair := range []roleKey{{a, m}, {b, m}, {a, n}, {b, n}} {
		if !slices.Contains(source.seen, pair) {
			t.Fatal("pair missing", pair, source.seen)
		}
	}
	status := map[uuid.UUID][2]string{}
	for _, item := range got.Items {
		status[item.Candidate.DocumentID] = [2]string{item.Candidate.AuthorStatus, item.Candidate.MentionStatus}
	}
	if status[good] != [2]string{"verified", "verified"} || status[other] != [2]string{"verified", "verified"} || status[wrong] != [2]string{"verified", "unknown"} {
		t.Fatal("cross-pair or reverse edge became evidence", status)
	}
	scope.change = "Writer"
	scope.calls = map[string]int{}
	source.seen = nil
	stale, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.Items) != 0 || len(source.seen) != 4 {
		t.Fatal("author revocation survived post-read check", stale, err)
	}
	scope.change = ""
	scope.calls = map[string]int{}
	source.seen = nil
	source.fail = roleKey{b, n}
	failed, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrStructuredEvidenceUnavailable) || len(failed.Items) != 0 || len(source.seen) != 4 {
		t.Fatal("one failed pair silently disappeared", failed, err)
	}
}
func TestAutomaticNamedAuthorRelativeRejectsOverlargePairScopeBeforeRetrieval(t *testing.T) {
	authors, mentions := []ScopedPerson{}, []ScopedPerson{}
	for i := 0; i < 5; i++ {
		authors = append(authors, ScopedPerson{ID: uuid.New(), Name: "Writer", MatchedBy: "first_name"})
		mentions = append(mentions, ScopedPerson{ID: uuid.New(), Name: "Family", MatchedBy: "private_alias"})
	}
	plan := AutomaticCriteriaPlan{Query: "letters by Writer mentioning Family, the author's sister", People: []AutomaticPersonCriterion{
		{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: authors, People: authors},
		{Role: "mentioned", Name: "Family", NameStatus: "quoted", DocumentDependent: true, NamePeople: mentions, People: mentions, Relations: []AutomaticRelationCriterion{{Raw: "author's sister", Direction: "to_author", Value: "sister", Status: "exact"}}},
	}}
	source := &automaticPairSource{}
	stores := AutomaticTopicStores{People: &automaticTwoScopes{byName: map[string][]ScopedPerson{"Writer": authors, "Family": mentions}, calls: map[string]int{}}, Structured: StructuredWindowStores{Metadata: source}}
	result, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(result.Items) != 0 || len(source.seen) != 0 {
		t.Fatal("25th pair caused silent truncation", result, err)
	}
}
