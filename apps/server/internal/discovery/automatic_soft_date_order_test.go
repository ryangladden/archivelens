package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutomaticSoftDatePrefersInRangeOnlyAmongComparableBoundedResults(t *testing.T) {
	near, unknown, inside := uuid.New(), uuid.New(), uuid.New()
	before := "1970"
	outsideDate := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC)
	insideDate := time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	source := &automaticRelativeCandidates{ids: []uuid.UUID{near, unknown, inside}}
	stores := AutomaticTopicStores{SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source, Revalidator: windowRecheckStub{},
		Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
			near:    {DocumentID: near, DocumentType: "letter", DocumentDate: &outsideDate, DatePrecision: "day"},
			unknown: {DocumentID: unknown, DocumentType: "letter"},
			inside:  {DocumentID: inside, DocumentType: "letter", DocumentDate: &insideDate, DatePrecision: "year"},
		}}}}
	plan := AutomaticCriteriaPlan{Query: "letters before 1970", DocumentTypes: []string{"letter"}, Date: &DateIntent{Before: &before}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 3 || len(got.DateChecks) != 3 || got.DateFallbackStatus != "unavailable" ||
		got.Items[0].Candidate.DocumentID != inside || got.DateChecks[0].Status != "verified" ||
		got.Items[1].Candidate.DocumentID != near || got.DateChecks[1].Status != "near" ||
		got.Items[2].Candidate.DocumentID != unknown || got.DateChecks[2].Status != "unknown" ||
		got.Items[0].Candidate.TopicTier != "unsupported" || got.Items[1].Candidate.CandidateLimited {
		t.Fatal("soft date failed to prefer checked in-range evidence or invented topical support", got, err)
	}
}
func TestAutomaticNearDateProximityIsOnlyAComparableSoftTieBreak(t *testing.T) {
	closeID := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	farID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	straddlingID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	before := "1969-10-10"
	closeDate := time.Date(1969, 10, 10, 0, 0, 0, 0, time.UTC)
	farDate := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC)
	straddlingYear := time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
	stores := AutomaticTopicStores{SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{
		Revalidator: windowRecheckStub{}, Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
			closeID:      {DocumentID: closeID, DocumentType: "letter", DocumentDate: &closeDate, DatePrecision: "day"},
			farID:        {DocumentID: farID, DocumentType: "letter", DocumentDate: &farDate, DatePrecision: "day"},
			straddlingID: {DocumentID: straddlingID, DocumentType: "letter", DocumentDate: &straddlingYear, DatePrecision: "year"},
		}},
	}}
	plan := AutomaticCriteriaPlan{Query: "letters before 1969-10-10", DocumentTypes: []string{"letter"}, Date: &DateIntent{Before: &before}}
	for _, order := range [][]uuid.UUID{{farID, straddlingID, closeID}, {closeID, farID, straddlingID}} {
		stores.Structured.Metadata = &automaticRelativeCandidates{ids: order}
		got, err := stores.Load(context.Background(), uuid.New(), plan)
		if err != nil || len(got.Items) != 3 || got.Items[0].Candidate.DocumentID != closeID ||
			got.Items[1].Candidate.DocumentID != farID || got.Items[2].Candidate.DocumentID != straddlingID ||
			got.Items[0].Candidate.DateStatus != "near" || got.Items[1].Candidate.DateStatus != "near" ||
			got.Items[2].Candidate.DateStatus != "unknown" ||
			got.Items[0].Candidate.DatePreference <= got.Items[1].Candidate.DatePreference ||
			got.DateFallbackStatus != "unavailable" {
			t.Fatal("nearer date lost to source order or a straddling year", got, err)
		}
	}
}

func TestAutomaticRequestedAuthorStillLeadsComparableDatePreference(t *testing.T) {
	near, inside, author := uuid.New(), uuid.New(), uuid.New()
	before := "1970"
	nearDate := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC)
	insideDate := time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	writer := []ScopedPerson{{ID: author, Name: "Writer Name", MatchedBy: "first_name"}}
	source := &automaticRelativeCandidates{ids: []uuid.UUID{inside, near}}
	stores := AutomaticTopicStores{SpanRanges: automaticRangeStub{}, People: &automaticTwoScopes{byName: map[string][]ScopedPerson{"Writer": writer}, calls: map[string]int{}},
		Structured: StructuredWindowStores{Metadata: source, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true},
			Evidence: automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
				near:   {DocumentID: near, DocumentDate: &nearDate, DatePrecision: "day", People: []ConfirmedAssociation{{PersonID: author, Role: "author"}}},
				inside: {DocumentID: inside, DocumentDate: &insideDate, DatePrecision: "day"},
			}}}}
	plan := AutomaticCriteriaPlan{Query: "letters by Writer before 1970", Date: &DateIntent{Before: &before},
		People: []AutomaticPersonCriterion{{Role: "author", Name: "Writer", NameStatus: "quoted", NamePeople: writer, People: writer}}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 2 || got.Items[0].Candidate.DocumentID != near ||
		got.Items[0].Candidate.AuthorStatus != "verified" || got.Items[0].Candidate.DateStatus != "near" ||
		got.Items[1].Candidate.DocumentID != inside || got.Items[1].Candidate.DateStatus != "verified" {
		t.Fatal("soft date outranked a checked requested author", got, err)
	}
}

func TestAutomaticExactTopicStillLeadsAnInRangeSemanticOnlyCandidate(t *testing.T) {
	stores, plan, classified, semantic, _, _ := automaticTopicFixture()
	before := "1970"
	plan.Date = &DateIntent{Before: &before}
	plan.Query = "joy before 1970 about moving"
	old := time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	newDate := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC)
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
		classified: {DocumentID: classified, DocumentDate: &newDate, DatePrecision: "day"},
		semantic:   {DocumentID: semantic, DocumentDate: &old, DatePrecision: "day"},
	}}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.Items) != 2 || got.Items[0].Candidate.DocumentID != classified || got.Items[0].Candidate.TopicTier != "exact" ||
		got.Items[0].Candidate.DateStatus != "near" || got.Items[1].Candidate.DocumentID != semantic ||
		got.Items[1].Candidate.TopicTier != "semantic_candidate" || got.Items[1].Candidate.DateStatus != "verified" ||
		got.DateFallbackStatus != "unavailable" {
		t.Fatal("date preference overrode coherent exact topical evidence or implied fallback", got, err)
	}
}
