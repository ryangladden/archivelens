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

type roleKey struct{ author, mention uuid.UUID }
type roleBucketStore struct {
	buckets map[roleKey][]uuid.UUID
	fail    roleKey
}

func (s roleBucketStore) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	key := roleKey{q.AuthorID, q.MentionID}
	if key == s.fail {
		return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
	}
	return CandidateSelection[uuid.UUID]{Items: s.buckets[key]}, nil
}

type mentionBucketStore struct{ buckets map[uuid.UUID][]uuid.UUID }

func (s mentionBucketStore) FindStructuredCandidates(_ context.Context, _ uuid.UUID, q StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	return CandidateSelection[uuid.UUID]{Items: s.buckets[q.MentionID]}, nil
}

type denyMentionSelector struct{ denied uuid.UUID }

func (s denyMentionSelector) CanSelect(_ context.Context, _ uuid.UUID, _ string, id uuid.UUID) (bool, error) {
	return id != s.denied, nil
}

func TestAuthorAndMentionSourcesShareBoundedSlotsFairly(t *testing.T) {
	a, b, m, n, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: a, AuthorName: "A", MentionID: m, MentionName: "M"}
	otherAuthor := first
	otherAuthor.AuthorID, otherAuthor.AuthorName = b, "B"
	otherMention := first
	otherMention.MentionID, otherMention.MentionName = n, "N"
	q := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{otherAuthor}, MentionAlternatives: []StructuredCandidateQuery{otherMention}}
	if err := validateMentionAlternatives(q); err != nil {
		t.Fatal(err)
	}
	buckets := map[roleKey][]uuid.UUID{}
	for _, key := range []roleKey{{a, m}, {b, m}, {a, n}} {
		for i := 0; i < MaxStructuredDocuments; i++ {
			buckets[key] = append(buckets[key], uuid.New())
		}
	}
	selected, err := (StructuredWindowStores{Metadata: roleBucketStore{buckets: buckets}}).findMentionAlternatives(context.Background(), user, q)
	if err != nil || !selected.CandidateLimited || len(selected.Items) != MaxStructuredDocuments {
		t.Fatalf("role sources not bounded: %+v %v", selected, err)
	}
	counts := map[roleKey]int{}
	for _, id := range selected.Items {
		for key, items := range buckets {
			for _, candidate := range items {
				if id == candidate {
					counts[key]++
					break
				}
			}
		}
	}
	for _, key := range []roleKey{{a, m}, {b, m}, {a, n}} {
		if counts[key] < 60 {
			t.Fatalf("one selected role's independent source was starved: %+v", counts)
		}
	}
}

func TestDirectedAuthorMentionCrossProductIsCompleteBoundedAndCannotSkipFailedPair(t *testing.T) {
	a, b, m, n, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: a, AuthorName: "Writer", MentionID: m, MentionName: "Family", MentionRelationshipToAuthor: "sister"}
	otherAuthor := first
	otherAuthor.AuthorID = b
	otherMention := first
	otherMention.MentionID = n
	q := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{otherAuthor}, MentionAlternatives: []StructuredCandidateQuery{otherMention}, PairAuthorMentions: true}
	if err := validateMentionAlternatives(q); err != nil {
		t.Fatal(err)
	}
	buckets := map[roleKey][]uuid.UUID{}
	for _, pair := range []roleKey{{a, m}, {b, m}, {a, n}, {b, n}} {
		for i := 0; i < MaxStructuredDocuments; i++ {
			buckets[pair] = append(buckets[pair], uuid.New())
		}
	}
	selected, err := (StructuredWindowStores{Metadata: roleBucketStore{buckets: buckets}}).findMentionAlternatives(context.Background(), user, q)
	if err != nil || !selected.CandidateLimited || len(selected.Items) != MaxStructuredDocuments {
		t.Fatal("pair reads were truncated or not capped", selected, err)
	}
	counts := map[roleKey]int{}
	for _, id := range selected.Items {
		for pair, ids := range buckets {
			for _, item := range ids {
				if id == item {
					counts[pair]++
					break
				}
			}
		}
	}
	for _, pair := range []roleKey{{a, m}, {b, m}, {a, n}, {b, n}} {
		if counts[pair] != MaxStructuredDocuments/4 {
			t.Fatal("one pair starved before the shared cap", pair, counts)
		}
	}
	_, err = (StructuredWindowStores{Metadata: roleBucketStore{buckets: buckets, fail: roleKey{b, n}}}).findMentionAlternatives(context.Background(), user, q)
	if !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("failed last pair silently disappeared", err)
	}
	bad := q
	bad.MentionAlternatives = []StructuredCandidateQuery{otherMention}
	bad.MentionAlternatives[0].MentionRelationshipToAuthor = "wife"
	if err := validateMentionAlternatives(bad); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("cross-paired different relationships", err)
	}
	bad = q
	bad.PairAuthorMentions = false
	bad.Metadata = nil
	if err := validateMentionAlternatives(bad); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing primary selection admitted", err)
	}
}

func TestFailedAdditionalAuthorSourceCannotSilentlyDisappear(t *testing.T) {
	a, b, m, doc, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: a, AuthorName: "A", MentionID: m, MentionName: "M"}
	other := first
	other.AuthorID, other.AuthorName = b, "B"
	q := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{other}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	stores := StructuredWindowStores{Metadata: roleBucketStore{buckets: map[roleKey][]uuid.UUID{{a, m}: {doc}}, fail: roleKey{b, m}},
		Taxonomy: windowTaxonomyStub{ids: []uuid.UUID{doc}}, Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{},
		Persons: denyMentionSelector{}, Status: windowStatusStub{status: "matched"}, Criteria: windowCriteriaStub{status: "matched"}, Segments: windowSegmentsStub{}}
	w, err := stores.Load(context.Background(), user, q)
	if err != nil || len(w.Evidence) != 1 || !w.MetadataUnavailable {
		t.Fatalf("one failed selected author source was hidden: %+v %v", w, err)
	}
	out, err := ExplainStructuredWindow(q, w)
	if err != nil || len(out.Documents) != 1 {
		t.Fatal("degraded author explanation missing", err)
	}
	authors := map[int]string{}
	for _, item := range out.Documents[0].Criteria {
		if item.Criterion == ScoreAuthor {
			authors[item.SelectionIndex] = item.Status
		}
	}
	if len(authors) != 2 || authors[0] != "unavailable" || authors[1] != "unavailable" {
		t.Fatal("failed author source became a match or a nonmatch", authors)
	}
	stores.Persons = denyMentionSelector{denied: b}
	if revoked, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceChanged) || len(revoked.Evidence) != 0 {
		t.Fatal("degraded path leaked after second author revocation", revoked, err)
	}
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
