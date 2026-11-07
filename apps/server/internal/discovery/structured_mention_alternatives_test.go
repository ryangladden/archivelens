package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type mentionAlternativesStore struct {
	first, second, a, b, shared uuid.UUID
	fail                        uuid.UUID
}

func (s mentionAlternativesStore) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	if q.MentionID == s.fail {
		return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
	}
	if q.MentionID == s.first {
		return CandidateSelection[uuid.UUID]{Items: []uuid.UUID{s.shared, s.a}}, nil
	}
	if q.MentionID == s.second {
		return CandidateSelection[uuid.UUID]{Items: []uuid.UUID{s.shared, s.b}}, nil
	}
	return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
}

type mentionBucketStore struct{ buckets map[uuid.UUID][]uuid.UUID }

func (s mentionBucketStore) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	return CandidateSelection[uuid.UUID]{Items: s.buckets[q.MentionID]}, nil
}

type denyMentionSelector struct{ denied uuid.UUID }

func (s denyMentionSelector) CanSelect(_ context.Context, _ uuid.UUID, _ string, id uuid.UUID) (bool, error) {
	return id != s.denied, nil
}

func TestMentionSourcesReserveSlotsBeforeSharedWindowCap(t *testing.T) {
	first, second, user := uuid.New(), uuid.New(), uuid.New()
	buckets := map[uuid.UUID][]uuid.UUID{first: {}, second: {}}
	for i := 0; i < MaxStructuredDocuments; i++ {
		buckets[first] = append(buckets[first], uuid.New())
		buckets[second] = append(buckets[second], uuid.New())
	}
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{MentionID: first, MentionName: "First"}, MentionAlternatives: []StructuredCandidateQuery{{MentionID: second, MentionName: "Second"}}}
	if err := validateMentionAlternatives(q); err != nil {
		t.Fatal(err)
	}
	store := StructuredWindowStores{Metadata: mentionBucketStore{buckets: buckets}}
	selected, err := store.findMentionAlternatives(context.Background(), user, q)
	if err != nil || len(selected.Items) != MaxStructuredDocuments || !selected.CandidateLimited {
		t.Fatalf("distinct mention sources did not share cap: %+v %v", selected, err)
	}
	seenFirst, seenSecond := 0, 0
	for _, id := range selected.Items {
		for _, from := range buckets[first] {
			if from == id {
				seenFirst++
				break
			}
		}
		for _, from := range buckets[second] {
			if from == id {
				seenSecond++
				break
			}
		}
	}
	if seenFirst != 100 || seenSecond != 100 {
		t.Fatalf("one mention suppressed the other before the cap: %d %d", seenFirst, seenSecond)
	}
}

func TestStructuredWindowKeepsMultipleMentionSourcesAndEvidenceDistinct(t *testing.T) {
	user, author, bea, cy, a, b, shared := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: author, AuthorName: "Author", MentionID: bea, MentionName: "Bea", MentionRelationshipToUser: "wife", DocumentType: "letter"}
	second := first
	second.MentionID, second.MentionName = cy, "Cy"
	second.MentionRelationshipToUser = ""
	second.MentionRelationshipToAuthor = "sister"
	q := StructuredWindowRequest{Metadata: &first, MentionAlternatives: []StructuredCandidateQuery{second}}
	stores := StructuredWindowStores{Metadata: mentionAlternativesStore{first: bea, second: cy, a: a, b: b, shared: shared},
		Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}, Persons: denyMentionSelector{}}
	w, err := stores.Load(context.Background(), user, q)
	if err != nil || len(w.Evidence) != 3 || len(w.MetadataCriteria) != 12 {
		t.Fatalf("multiple mention sources or criteria were dropped: %+v %v", w, err)
	}
	byDoc := map[uuid.UUID]bool{}
	for _, item := range w.Evidence {
		byDoc[item.DocumentID] = true
	}
	if !byDoc[a] || !byDoc[b] || !byDoc[shared] {
		t.Fatal("round-robin candidate merge lost an independent mention source", byDoc)
	}
	explained, err := ExplainStructuredWindow(q, w)
	if err != nil || len(explained.Documents) != 3 {
		t.Fatal("plural mentioned criteria did not explain", err)
	}
	for _, doc := range explained.Documents {
		indices := map[int]bool{}
		for _, criterion := range doc.Criteria {
			if criterion.Criterion == ScoreMention {
				indices[criterion.SelectionIndex] = true
				if criterion.Status != "unknown" {
					t.Fatal("missing permitted association became a match", criterion)
				}
			}
		}
		if len(doc.Criteria) != 4 || !indices[0] || !indices[1] {
			t.Fatal("a reviewed mention was omitted or conflated", doc)
		}
	}
	stores.Persons = denyMentionSelector{denied: cy}
	if revoked, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceChanged) || len(revoked.Evidence) != 0 {
		t.Fatal("second private alias escaped final recheck", revoked, err)
	}
	second.MentionID = bea
	if !errors.Is(validateMentionAlternatives(StructuredWindowRequest{Metadata: &first, MentionAlternatives: []StructuredCandidateQuery{second}}), ErrInvalidCandidate) {
		t.Fatal("duplicate selected identity accepted")
	}
	stores.Persons = denyMentionSelector{}
	stores.Metadata = mentionAlternativesStore{first: bea, second: cy, a: a, b: b, shared: shared, fail: cy}
	if missing, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceUnavailable) || len(missing.Evidence) != 0 {
		t.Fatal("one failed mention source silently dropped its criterion", missing, err)
	}
	q.Taxonomy = &ClassificationCandidateQuery{Emotions: []string{"joy"}}
	stores.Taxonomy = windowTaxonomyStub{ids: []uuid.UUID{shared}}
	stores.Status = windowStatusStub{status: "matched"}
	stores.Criteria = windowCriteriaStub{status: "matched"}
	stores.Segments = windowSegmentsStub{}
	partial, err := stores.Load(context.Background(), user, q)
	if err != nil || !partial.MetadataUnavailable || len(partial.Evidence) != 1 {
		t.Fatalf("independent taxonomy source was discarded: %+v %v", partial, err)
	}
	out, err := ExplainStructuredWindow(q, partial)
	if err != nil || len(out.Documents) != 1 || len(out.Documents[0].Criteria) != 5 ||
		out.Documents[0].Criteria[1].Criterion != ScoreMention || out.Documents[0].Criteria[1].Status != "unavailable" ||
		out.Documents[0].Criteria[3].SelectionIndex != 1 || out.Documents[0].Criteria[3].Status != "unavailable" ||
		out.Documents[0].Criteria[4].Status != "verified" {
		t.Fatalf("failed mentioned source became a private match: %+v %v", out, err)
	}
	stores.Persons = denyMentionSelector{denied: cy}
	if leaked, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked.Evidence) != 0 {
		t.Fatal("taxonomy alternative disclosed revoked second alias", leaked, err)
	}
}
