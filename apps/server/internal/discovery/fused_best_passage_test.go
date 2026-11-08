package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestFusedBestPassageUsesOneCheckedSegmentNotOverlappingLabelsOrHitCounts(t *testing.T) {
	first, second, semantic := uuid.New(), uuid.New(), uuid.New()
	run, segRun := uuid.New(), uuid.New()
	annFirst := fakeANNCandidate(first)
	annFirst.SegmentationRunID = segRun
	annFirst.Cosine = 0.91
	annOnly := fakeANNCandidate(semantic)
	annOnly.Cosine = 0.99 // raw similarity cannot outrank verified requested labels
	mk := func(doc uuid.UUID, emotion, theme string) ClassifiedSegment {
		item := ClassifiedSegment{DocumentID: doc, SegmentID: uuid.New(), SegmentationRunID: segRun, ClassificationRunID: run,
			FirstSpanID: uuid.New(), LastSpanID: uuid.New()}
		if emotion != "" {
			item.Emotions = []string{emotion}
		}
		if theme != "" {
			item.Themes = []string{theme}
		}
		return item
	}
	joy := mk(first, "joy", "")
	joy.SegmentID, joy.FirstSpanID, joy.LastSpanID = annFirst.SegmentID, annFirst.FirstSpanID, annFirst.LastSpanID
	family := mk(first, "", "family_life")
	coherent := mk(first, "joy", "family_life")
	adjacent := mk(second, "", "education_learning")
	q := StructuredWindowRequest{Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}, Themes: []string{"family_life", "education_learning"},
		Mappings: []StructuredTaxonomyMapping{{Criterion: ScoreEmotion, Label: "joy", RequestedTerm: "joy", Match: "exact"},
			{Criterion: ScoreTheme, Label: "family_life", RequestedTerm: "family", Match: "exact"},
			{Criterion: ScoreTheme, Label: "education_learning", RequestedTerm: "school memories", Match: "adjacent"}}}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: first}, {DocumentID: second}},
		MetadataCriteria: []StructuredMetadataCriterion{}, Classification: []ClassificationStatus{{DocumentID: first, Status: "matched"}, {DocumentID: second, Status: "matched"}},
		Passages: []ClassifiedDocumentEvidence{{DocumentID: first, Segments: []ClassifiedSegment{joy, family, coherent}},
			{DocumentID: second, Segments: []ClassifiedSegment{adjacent}}}}
	for _, doc := range []uuid.UUID{first, second} {
		for _, item := range []struct {
			kind  ScoreCriterion
			label string
		}{
			{ScoreEmotion, "joy"}, {ScoreTheme, "family_life"}, {ScoreTheme, "education_learning"},
		} {
			status := "not_matched"
			if doc == first && item.label != "education_learning" || doc == second && item.label == "education_learning" {
				status = "matched"
			}
			w.Criteria = append(w.Criteria, ClassificationCriterionStatus{DocumentID: doc, Criterion: item.kind, Label: item.label,
				Status: status, ClassificationRunID: run, SegmentationRunID: segRun})
		}
	}
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: first}, {DocumentID: second}, {DocumentID: semantic}},
		Candidates: DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{
			{DocumentID: first, Structured: true, ANN: true, ANNReferences: []ANNCandidate{annFirst}},
			{DocumentID: second, Structured: true}, {DocumentID: semantic, ANN: true, ANNReferences: []ANNCandidate{annOnly}},
		}}}
	refs, err := ReferencesForFusedPassages(fused, w)
	if err != nil || len(refs) != 5 {
		t.Fatal("same classified and ANN segment should occur once", err, len(refs))
	}
	read := make([]CurrentSegmentSpanRange, 0, len(refs))
	for _, ref := range refs {
		rangeFor := CurrentSegmentSpanRange{SpanRangeReference: ref, FirstOrdinal: 0, LastOrdinal: 10}
		switch ref.SegmentID {
		case family.SegmentID:
			rangeFor.FirstOrdinal, rangeFor.LastOrdinal = 1, 11 // ~91% overlap with joy
		case coherent.SegmentID:
			rangeFor.FirstOrdinal, rangeFor.LastOrdinal = 30, 40
		}
		read = append(read, rangeFor)
	}
	groups, err := GroupCurrentPassageRanges(refs, read)
	if err != nil || len(groups) != 4 {
		t.Fatal("near-duplicate segments did not group for display", err, groups)
	}
	if _, err := ExplainStructuredWindow(q, w); err != nil {
		t.Fatal("taxonomy window not valid", err)
	}
	if _, err := ReferencesForFusedPassages(fused, w); err != nil {
		t.Fatal("fused references not valid", err)
	}
	best, err := SelectFusedBestPassages(q, w, fused, groups)
	if err != nil || len(best) != 3 || best[0].SegmentID != coherent.SegmentID || best[0].ExactCategories != 2 ||
		best[0].TopicTier != "exact" || best[1].SegmentID != adjacent.SegmentID || best[1].TopicTier != "adjacent" ||
		best[2].SegmentID != annOnly.SegmentID || best[2].TopicTier != "semantic_candidate" {
		t.Fatalf("cross-segment label pooling or raw cosine overrode verified category: %+v %v", best, err)
	}
	// Reverse the lane candidate order: verified exact and adjacent support
	// must outrank an ANN-only candidate even with a higher raw cosine.
	unordered := fused
	unordered.Documents = []StructuredEvidence{fused.Documents[2], fused.Documents[1], fused.Documents[0]}
	unordered.Candidates.Documents = []DiscoveryCandidateDocument{
		fused.Candidates.Documents[2], fused.Candidates.Documents[1], fused.Candidates.Documents[0],
	}
	unordered.Candidates.ANNLimited = true
	ordered, err := OrderFusedTopicalCandidates(q, w, unordered, groups)
	if err != nil || len(ordered) != 3 || ordered[0].DocumentID != first || ordered[0].ExactCategories != 2 ||
		ordered[0].TopicReasonCode != "single_segment_exact_classification" || ordered[0].ClassificationStatus != "matched" ||
		ordered[1].DocumentID != second || ordered[1].TopicTier != "adjacent" ||
		ordered[1].TopicReasonCode != "single_segment_adjacent_classification" ||
		ordered[2].DocumentID != semantic || ordered[2].TopicTier != "semantic_candidate" ||
		ordered[2].ClassificationStatus != "not_checked" || !ordered[0].CandidateLimited || !ordered[2].ANNSelected {
		t.Fatalf("bounded topic ordering falsely promoted raw ANN or forgot missing classification: %+v %v", ordered, err)
	}
	store := &spanRangeStub{read: read}
	viaStore, err := LoadAndSelectFusedBestPassages(context.Background(), uuid.New(), q, w, fused, store)
	if err != nil || !store.called || len(viaStore) != 3 || viaStore[0].SegmentID != coherent.SegmentID {
		t.Fatal("checked span loader was not part of the selection path", err, viaStore)
	}
	// Remove the only coherent two-category segment: the two near-duplicate
	// group members cannot join joy and family into a fabricated best match.
	w.Passages[0].Segments = w.Passages[0].Segments[:2]
	fewer := []SpanRangeReference{}
	for _, ref := range refs {
		if ref.SegmentID != coherent.SegmentID {
			fewer = append(fewer, ref)
		}
	}
	less := []CurrentSegmentSpanRange{}
	for _, item := range read {
		if item.SegmentID != coherent.SegmentID {
			less = append(less, item)
		}
	}
	grouped, err := GroupCurrentPassageRanges(fewer, less)
	if err != nil {
		t.Fatal(err)
	}
	best, err = SelectFusedBestPassages(q, w, fused, grouped)
	if err != nil || best[0].ExactCategories != 1 || best[0].TopicTier != "exact" {
		t.Fatal("overlapping members lent labels to each other", err, best)
	}
	grouped[0].Members[0].LastSpanID = uuid.New()
	if _, err = SelectFusedBestPassages(q, w, fused, grouped); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("forged grouped span reference was treated as current", err)
	}
	grouped[0].Members[0].LastSpanID = joy.LastSpanID
	w.Passages[0].Segments[0].ClassificationRunID = uuid.New()
	if _, err = SelectFusedBestPassages(q, w, fused, grouped); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale classified segment scored", err)
	}
	w.Passages[0].Segments[0].ClassificationRunID = run
	store.err = ErrStructuredEvidenceChanged
	if _, err = LoadAndSelectFusedBestPassages(context.Background(), uuid.New(), q, w, fused, store); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked geometry became empty result", err)
	}
}

func TestFusedBestPassageMetadataOnlyHasNoInventedSegmentOrSemanticPercentage(t *testing.T) {
	id := uuid.New()
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: id}}, MetadataCriteria: []StructuredMetadataCriterion{}}
	criteria, err := EvaluateStructuredRoleMetadata(w.Evidence[0], q, q.Metadata, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.MetadataCriteria = criteria
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: id}}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: id, Structured: true}}}}
	got, err := LoadAndSelectFusedBestPassages(context.Background(), uuid.New(), q, w, fused, &spanRangeStub{})
	if err != nil || len(got) != 1 || got[0].DocumentID != id || got[0].SegmentID != uuid.Nil || got[0].GroupIndex != -1 || got[0].TopicTier != "unsupported" {
		t.Fatal("metadata-only document invented passage evidence", err, got)
	}
}
