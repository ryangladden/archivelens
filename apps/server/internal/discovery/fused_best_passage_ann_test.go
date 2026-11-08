package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestFusedBestPassageLeavesFailedTaxonomyUnverifiedForANNOnlyCandidate(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	ann := fakeANNCandidate(id)
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: id}}, Candidates: DiscoveryCandidateFusion{
		ANNLimited: true, StructuredUnavailable: true, Documents: []DiscoveryCandidateDocument{{DocumentID: id, ANN: true, ANNReferences: []ANNCandidate{ann}}}}}
	w := StructuredWindow{MetadataCriteria: []StructuredMetadataCriterion{}, ClassificationUnavailable: true}
	q := StructuredWindowRequest{Taxonomy: &ClassificationCandidateQuery{Themes: []string{"family_life"}}}
	store := &spanRangeStub{read: []CurrentSegmentSpanRange{{SpanRangeReference: SpanRangeReference{ann.DocumentID, ann.SegmentID, ann.SegmentationRunID,
		ann.FirstSpanID, ann.LastSpanID}, FirstOrdinal: 2, LastOrdinal: 9}}}
	got, err := LoadAndSelectFusedBestPassages(context.Background(), user, q, w, fused, store)
	if err != nil || len(got) != 1 || got[0].TopicTier != "semantic_candidate" || got[0].ExactCategories != 0 ||
		!fused.Candidates.ANNLimited || !fused.Candidates.StructuredUnavailable {
		t.Fatal("failed taxonomy became a verified match or its lane status was erased", err, got)
	}
	store.err = ErrStructuredEvidenceChanged
	if _, err = LoadAndSelectFusedBestPassages(context.Background(), user, q, w, fused, store); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked ANN span returned an ordinary empty result", err)
	}
	w.ClassificationUnavailable = false
	if _, err = LoadAndSelectFusedBestPassages(context.Background(), user, q, w, fused, &spanRangeStub{read: store.read}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("success without complete taxonomy coverage was accepted", err)
	}
}
