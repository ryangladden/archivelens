package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func candidateRange(doc, run uuid.UUID, first, last int) CurrentSegmentSpanRange {
	return CurrentSegmentSpanRange{SpanRangeReference: SpanRangeReference{DocumentID: doc, SegmentationRunID: run,
		SegmentID: uuid.New(), FirstSpanID: uuid.New(), LastSpanID: uuid.New()}, FirstOrdinal: first, LastOrdinal: last}
}

func TestPassageOverlapRequiresPairwiseSameRunAndOrderedSpanEvidence(t *testing.T) {
	doc, other, run, oldRun := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	a := candidateRange(doc, run, 0, 99)
	b := candidateRange(doc, run, 18, 117) // 82% of shorter: near-duplicate passage
	c := candidateRange(doc, run, 36, 135) // overlaps b, but NOT a enough; don't chain
	d := candidateRange(doc, run, 80, 179) // normal segmentation overlap is NOT a near-duplicate
	otherDoc := candidateRange(other, run, 0, 99)
	otherRevision := candidateRange(doc, oldRun, 0, 99)
	read := []CurrentSegmentSpanRange{c, otherDoc, b, otherRevision, d, a}
	refs := []SpanRangeReference{a.SpanRangeReference, b.SpanRangeReference, c.SpanRangeReference, d.SpanRangeReference,
		otherDoc.SpanRangeReference, otherRevision.SpanRangeReference}
	groups, err := GroupCurrentPassageRanges(refs, read)
	if err != nil || len(groups) != 5 {
		t.Fatalf("overlap connected unrelated passages, documents, or revisions: %+v %v", groups, err)
	}
	foundAB := false
	for _, group := range groups {
		if len(group.Members) == 2 {
			foundAB = group.DocumentID == doc && group.SegmentationRunID == run && group.Members[0].SegmentID == a.SegmentID && group.Members[1].SegmentID == b.SegmentID
		}
	}
	if !foundAB {
		t.Fatal("large verified overlap not grouped without pooling distinct evidence", groups)
	}
	read[0].FirstOrdinal = 2
	read[0].LastOrdinal = 1
	if _, err := GroupCurrentPassageRanges(refs, read); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("inverted span ordinals treated as passage", err)
	}
	read[0] = c
	read[0].DocumentID = other
	if _, err := GroupCurrentPassageRanges(refs, read); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("cross-document span range was borrowed", err)
	}
	if _, err := GroupCurrentPassageRanges(refs, read[:5]); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing range silently became nonmatching", err)
	}
}

func TestFusedPassageReferencesDeduplicateOnlyTheSameSegmentAndRejectRevisionChange(t *testing.T) {
	doc := uuid.New()
	reference := fakeANNCandidate(doc)
	evidence := StructuredEvidence{DocumentID: doc, Title: "Current"}
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{evidence}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: doc, Structured: true, ANN: true, ANNReferences: []ANNCandidate{reference}}}}}
	classified := ClassifiedSegment{DocumentID: doc, SegmentID: reference.SegmentID, SegmentationRunID: reference.SegmentationRunID,
		FirstSpanID: reference.FirstSpanID, LastSpanID: reference.LastSpanID, ClassificationRunID: uuid.New()}
	extra := ClassifiedSegment{DocumentID: doc, SegmentID: uuid.New(), SegmentationRunID: reference.SegmentationRunID,
		FirstSpanID: uuid.New(), LastSpanID: uuid.New(), ClassificationRunID: classified.ClassificationRunID}
	window := StructuredWindow{Evidence: []StructuredEvidence{evidence}, Passages: []ClassifiedDocumentEvidence{{DocumentID: doc, Segments: []ClassifiedSegment{classified, extra}}}}
	refs, err := ReferencesForFusedPassages(fused, window)
	if err != nil || len(refs) != 2 || refs[0].SegmentID != reference.SegmentID || refs[1].SegmentID != extra.SegmentID {
		t.Fatalf("same segment was double-counted across lanes: %+v %v", refs, err)
	}
	window.Passages[0].Segments[0].LastSpanID = uuid.New()
	if _, err := ReferencesForFusedPassages(fused, window); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("conflicting span anchors for one segment were merged", err)
	}
	window.Passages[0].Segments[0] = classified
	window.Evidence[0].Title = "Changed"
	if _, err := ReferencesForFusedPassages(fused, window); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale structured window was grouped with newly checked ANN", err)
	}
}

type spanRangeStub struct {
	read   []CurrentSegmentSpanRange
	called bool
	err    error
}

func (s *spanRangeStub) LoadCurrentSegmentSpanRanges(_ context.Context, _ uuid.UUID, _ []SpanRangeReference) ([]CurrentSegmentSpanRange, error) {
	s.called = true
	return s.read, s.err
}
func TestPassageOverlapHandoffDoesNotInventMetadataOnlyPassages(t *testing.T) {
	id := uuid.New()
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: id}}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: id, Structured: true}}}}
	window := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: id}}}
	store := &spanRangeStub{}
	groups, err := LoadFusedPassageOverlap(context.Background(), uuid.New(), fused, window, store)
	if err != nil || len(groups) != 0 || store.called {
		t.Fatal("metadata-only search invented passage geometry", err, groups)
	}
	segment := fakeANNCandidate(id)
	fused.Candidates.Documents[0].ANN = true
	fused.Candidates.Documents[0].ANNReferences = []ANNCandidate{segment}
	store.err = ErrStructuredEvidenceUnavailable
	if _, err = LoadFusedPassageOverlap(context.Background(), uuid.New(), fused, window, store); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("range reader outage was treated as no passage", err)
	}
}
