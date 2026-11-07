package discovery

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func fakeANNCandidate(doc uuid.UUID) ANNCandidate {
	return ANNCandidate{DocumentID: doc, SegmentID: uuid.New(), EmbeddingID: uuid.New(), SegmentationRunID: uuid.New(), EmbeddingRunID: uuid.New(),
		FirstSpanID: uuid.New(), LastSpanID: uuid.New(), ContentSHA256: strings.Repeat("a", 64), Cosine: 0.7}
}

func TestDiscoveryFusionReservesIndependentQuotasAndDeduplicatesDocuments(t *testing.T) {
	structured := CandidateSelection[uuid.UUID]{Items: make([]uuid.UUID, 0, 200)}
	ann := &ANNWindow{Segments: make([]ANNCandidate, 0, 201)}
	for i := 0; i < 200; i++ {
		structured.Items = append(structured.Items, uuid.New())
	}
	ann.Segments = append(ann.Segments, fakeANNCandidate(structured.Items[0]))
	for i := 0; i < 200; i++ {
		ann.Segments = append(ann.Segments, fakeANNCandidate(uuid.New()))
	}
	got, err := ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{Structured: structured, ANN: ann, StructuredRequested: true, ANNRequested: true})
	if err != nil || len(got.Documents) != MaxStructuredDocuments || !got.Limited || !got.StructuredLimited || !got.ANNLimited ||
		got.Documents[0].DocumentID != structured.Items[0] || !got.Documents[0].Structured || !got.Documents[0].ANN ||
		len(got.Documents[0].ANNReferences) != 1 || got.Documents[100].Structured || !got.Documents[100].ANN {
		t.Fatalf("one lane starved the other, duplicate counted, or limits hidden: %+v %v", got, err)
	}
	seen := map[uuid.UUID]bool{}
	for _, doc := range got.Documents {
		if seen[doc.DocumentID] {
			t.Fatal("one document appeared twice")
		}
		seen[doc.DocumentID] = true
	}
	ann.Segments[0].Cosine = 0.2
	if got.Documents[0].ANNReferences[0].Cosine != 0.7 {
		t.Fatal("fusion aliased mutable ANN input")
	}
}

func TestDiscoveryFusionPreservesLaneDegradationWithoutPretendingNonmatches(t *testing.T) {
	id := uuid.New()
	ann := &ANNWindow{Segments: []ANNCandidate{fakeANNCandidate(id)}}
	got, err := ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{StructuredRequested: true, StructuredUnavailable: true, ANNRequested: true, ANN: ann})
	if err != nil || !got.StructuredUnavailable || got.ANNUnavailable || len(got.Documents) != 1 || got.Documents[0].Structured {
		t.Fatalf("failed structured lane turned into a match/nonmatch: %+v %v", got, err)
	}
	got, err = ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{StructuredRequested: true, Structured: CandidateSelection[uuid.UUID]{Items: []uuid.UUID{id}}, ANNRequested: true, ANNUnavailable: true})
	if err != nil || !got.ANNUnavailable || len(got.Documents) != 1 || got.Documents[0].ANN {
		t.Fatalf("failed ANN lane was disguised: %+v %v", got, err)
	}
	if _, err = ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{StructuredRequested: true, StructuredUnavailable: true, ANNRequested: true, ANNUnavailable: true}); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("two failed sources became empty success", err)
	}
	if _, err = ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{ANNRequested: true}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing ANN source became empty success", err)
	}
}

func TestDiscoveryFusionRejectsUnsafeReferencesAndMarksPassageCaps(t *testing.T) {
	id := uuid.New()
	ann := &ANNWindow{Segments: make([]ANNCandidate, 6)}
	for i := range ann.Segments {
		ann.Segments[i] = fakeANNCandidate(id)
	}
	input := DiscoveryFusionInput{ANNRequested: true, ANN: ann}
	got, err := ShapeDiscoveryCandidateFusion(input)
	if err != nil || len(got.Documents) != 1 || !got.Documents[0].ANNPassagesLimited || !got.ANNLimited || !got.Limited ||
		len(got.Documents[0].ANNReferences) != MaxAdditionalPassages+1 {
		t.Fatalf("per-document ANN cap was hidden: %+v %v", got, err)
	}
	ann.Segments[1].SegmentID = ann.Segments[0].SegmentID
	if _, err = ShapeDiscoveryCandidateFusion(input); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("duplicate segment credited twice", err)
	}
	ann.Segments[1] = fakeANNCandidate(id)
	ann.Segments[1].ContentSHA256 = "private\ntext"
	if _, err = ShapeDiscoveryCandidateFusion(input); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("invalid segment hash reached fusion", err)
	}
	ann.Segments[1] = fakeANNCandidate(id)
	ann.Segments[1].Cosine = math.NaN()
	if _, err = ShapeDiscoveryCandidateFusion(input); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("nonfinite cosine reached future scorer", err)
	}
}
