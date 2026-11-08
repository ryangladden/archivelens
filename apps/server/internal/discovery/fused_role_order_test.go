package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestFusedRolePriorityIsCheckedTieBreakerNotAdditiveTopicalEvidence(t *testing.T) {
	strong, one, multiple, weak, annOnly := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	a, b := uuid.New(), uuid.New()
	base := StructuredCandidateQuery{AuthorID: a, AuthorName: "A"}
	alternative := base
	alternative.AuthorID, alternative.AuthorName = b, "B"
	q := StructuredWindowRequest{Metadata: &base, AuthorAlternatives: []StructuredCandidateQuery{alternative},
		Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}, Themes: []string{"family_life", "education_learning"}, Mappings: []StructuredTaxonomyMapping{
			{Criterion: ScoreEmotion, RequestedTerm: "joy", Label: "joy", Match: "exact"},
			{Criterion: ScoreTheme, RequestedTerm: "family", Label: "family_life", Match: "exact"},
			{Criterion: ScoreTheme, RequestedTerm: "school memories", Label: "education_learning", Match: "adjacent"},
		}}}
	run, segRun := uuid.New(), uuid.New()
	w := StructuredWindow{MetadataCriteria: []StructuredMetadataCriterion{}, Evidence: []StructuredEvidence{
		{DocumentID: strong},
		{DocumentID: one, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}}},
		{DocumentID: multiple, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: b, Role: "author"}}},
		{DocumentID: weak, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: b, Role: "author"}}},
	}}
	for _, e := range w.Evidence {
		checks, err := EvaluateStructuredRoleMetadata(e, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, checks...)
		segment := ClassifiedSegment{DocumentID: e.DocumentID, SegmentID: uuid.New(), ClassificationRunID: run,
			SegmentationRunID: segRun, FirstSpanID: uuid.New(), LastSpanID: uuid.New()}
		if e.DocumentID == weak {
			segment.Themes = []string{"education_learning"}
		} else {
			segment.Emotions = []string{"joy"}
			if e.DocumentID == strong {
				segment.Themes = []string{"family_life"}
			}
		}
		w.Passages = append(w.Passages, ClassifiedDocumentEvidence{DocumentID: e.DocumentID, Segments: []ClassifiedSegment{segment}})
		w.Classification = append(w.Classification, ClassificationStatus{DocumentID: e.DocumentID, Status: "matched"})
		for _, item := range []struct {
			kind  ScoreCriterion
			label string
		}{
			{ScoreEmotion, "joy"}, {ScoreTheme, "family_life"}, {ScoreTheme, "education_learning"},
		} {
			status := "not_matched"
			for _, label := range segment.Emotions {
				if item.kind == ScoreEmotion && label == item.label {
					status = "matched"
				}
			}
			for _, label := range segment.Themes {
				if item.kind == ScoreTheme && label == item.label {
					status = "matched"
				}
			}
			w.Criteria = append(w.Criteria, ClassificationCriterionStatus{DocumentID: e.DocumentID, Criterion: item.kind, Label: item.label,
				Status: status, ClassificationRunID: run, SegmentationRunID: segRun})
		}
	}
	ann := fakeANNCandidate(annOnly)
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{
		{DocumentID: weak, People: w.Evidence[3].People}, w.Evidence[1], {DocumentID: annOnly}, w.Evidence[2], w.Evidence[0],
	}, Candidates: DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{
		{DocumentID: weak, Structured: true}, {DocumentID: one, Structured: true}, {DocumentID: annOnly, ANN: true, ANNReferences: []ANNCandidate{ann}},
		{DocumentID: multiple, Structured: true}, {DocumentID: strong, Structured: true},
	}}}
	refs, err := ReferencesForFusedPassages(fused, w)
	if err != nil {
		t.Fatal(err)
	}
	read := make([]CurrentSegmentSpanRange, 0, len(refs))
	for _, ref := range refs {
		read = append(read, CurrentSegmentSpanRange{SpanRangeReference: ref, FirstOrdinal: 1, LastOrdinal: 5})
	}
	groups, err := GroupCurrentPassageRanges(refs, read)
	if err != nil {
		t.Fatal(err)
	}
	ordered, err := OrderFusedTopicalCandidates(q, w, fused, groups)
	if err != nil || len(ordered) != 5 || ordered[0].DocumentID != strong || ordered[0].ExactCategories != 2 ||
		ordered[1].DocumentID != multiple || ordered[1].AuthorTier != "preferred" || ordered[1].AuthorMatches != 2 ||
		ordered[2].DocumentID != one || ordered[2].AuthorTier != "preferred" || ordered[2].AuthorMatches != 1 ||
		ordered[3].DocumentID != weak || ordered[3].TopicTier != "adjacent" || ordered[3].AuthorTier != "ordinary" ||
		ordered[4].DocumentID != annOnly || ordered[4].AuthorStatus != "not_checked" || ordered[4].AuthorMatches != 0 {
		t.Fatalf("weak author overrode stronger topical evidence, or unseen ANN role was guessed: %+v %v", ordered, err)
	}
	// A forged role check cannot be promoted to author priority.
	w.MetadataCriteria[0].Status = "verified"
	if _, err = OrderFusedTopicalCandidates(q, w, fused, groups); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("forged verified author accepted", err)
	}
}

func TestFusedRolePriorityMetadataOnlyCanPreferVerifiedAuthor(t *testing.T) {
	a, id, other := uuid.New(), uuid.New(), uuid.New()
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{AuthorID: a, AuthorName: "A"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: other}, {DocumentID: id, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}}}}, MetadataCriteria: []StructuredMetadataCriterion{}}
	for _, doc := range w.Evidence {
		checks, err := EvaluateStructuredRoleMetadata(doc, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, checks...)
	}
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{w.Evidence[0], w.Evidence[1]}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: other, Structured: true}, {DocumentID: id, Structured: true}}}}
	got, err := OrderFusedTopicalCandidates(q, w, fused, nil)
	if err != nil || len(got) != 2 || got[0].DocumentID != id || got[0].AuthorTier != "preferred" ||
		got[0].AuthorStatus != "verified" || got[0].BestSegmentID != uuid.Nil || got[1].AuthorStatus != "unknown" {
		t.Fatal("metadata-only verified author lost preference or invented a passage", err, got)
	}
}
