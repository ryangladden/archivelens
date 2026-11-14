package discovery

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOriginalTaxonomyBindingRefusesUnalignedPrivateEvidence(t *testing.T) {
	owner := uuid.New()
	first, second := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002")
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ranks := []originalTaxonomyRank{
		{documentID: first, selectedSegmentID: uuid.New(), segmentationRunID: uuid.New(), classificationRunID: uuid.New(), exactCategories: 2, fingerprint: [32]byte{1}},
		{documentID: second, selectedSegmentID: uuid.New(), segmentationRunID: uuid.New(), classificationRunID: uuid.New(), exactCategories: 1, fingerprint: [32]byte{2}},
	}
	docs := []StructuredEvidence{
		{DocumentID: first, Title: "First", DocumentType: "letter", UpdatedAt: stamp},
		{DocumentID: second, Title: "Second", DocumentType: "letter", UpdatedAt: stamp},
	}
	sources := make([]ClassifiedSegment, 2)
	excerpts := make([]StructuredPassageText, 2)
	for i, rank := range ranks {
		sources[i] = ClassifiedSegment{DocumentID: rank.documentID, SegmentID: rank.selectedSegmentID,
			SegmentationRunID: rank.segmentationRunID, ClassificationRunID: rank.classificationRunID,
			FirstSpanID: uuid.New(), LastSpanID: uuid.New()}
		var err error
		excerpts[i], err = classifiedPassageFromContent(rank.documentID, rank.selectedSegmentID, "private full segment", []int32{2, 5})
		if err != nil {
			t.Fatal(err)
		}
	}
	bound, err := bindOriginalTaxonomyEvidence(owner, ranks, docs, sources, excerpts)
	if err != nil || len(bound) != 2 || bound[0].ref.documentID != first || bound[0].rankFingerprint != ranks[0].fingerprint ||
		bound[0].ref.classifiedWitness.contentDigest == ([32]byte{}) || bound[0].ref.metadataDigest != metadataSnapshotDigest(docs[0]) {
		t.Fatal("aligned original sources failed private binding", err)
	}
	assertReject := func(name string, ranks []originalTaxonomyRank, docs []StructuredEvidence, sources []ClassifiedSegment, excerpts []StructuredPassageText) {
		t.Helper()
		got, err := bindOriginalTaxonomyEvidence(owner, ranks, docs, sources, excerpts)
		if !errors.Is(err, ErrStructuredEvidenceChanged) || len(got) != 0 {
			t.Fatal(name, "escaped whole-order binding", got, err)
		}
	}
	changedDocs := append([]StructuredEvidence(nil), docs...)
	changedDocs[1].DocumentID = uuid.New()
	assertReject("later metadata mismatch", ranks, changedDocs, sources, excerpts)
	changedSources := append([]ClassifiedSegment(nil), sources...)
	changedSources[0].ClassificationRunID = uuid.New()
	assertReject("old source revision", ranks, docs, changedSources, excerpts)
	changedExcerpts := append([]StructuredPassageText(nil), excerpts...)
	changedExcerpts[1].SegmentID = uuid.New()
	assertReject("later excerpt mismatch", ranks, docs, sources, changedExcerpts)
	changedExcerpts[1] = excerpts[1]
	changedExcerpts[1].PagesLimited = true
	assertReject("truncated citation witness", ranks, docs, sources, changedExcerpts)
	changedRanks := append([]originalTaxonomyRank(nil), ranks...)
	changedRanks[0], changedRanks[1] = changedRanks[1], changedRanks[0]
	assertReject("changed document rank", changedRanks, docs, sources, excerpts)
	changedRanks = append([]originalTaxonomyRank(nil), ranks...)
	changedRanks[0].fingerprint = [32]byte{}
	assertReject("missing ranking witness", changedRanks, docs, sources, excerpts)
}
