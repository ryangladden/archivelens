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
	refs, err := ReferencesForFusedPassages(fused, w)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := GroupCurrentPassageRanges(refs, store.read)
	if err != nil {
		t.Fatal(err)
	}
	ordered, err := OrderFusedTopicalCandidates(q, w, fused, groups)
	if err != nil || len(ordered) != 1 || ordered[0].ClassificationStatus != "unavailable" ||
		ordered[0].TopicReasonCode != "uncalibrated_semantic_candidate" || !ordered[0].CandidateLimited {
		t.Fatal("degraded structured classification was silently scored or cap hidden", err, ordered)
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
