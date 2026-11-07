package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestClassificationCriteriaRecheckIsOrderIndependentButNeverRevisionIndependent(t *testing.T) {
	a, b, run := uuid.New(), uuid.New(), uuid.New()
	first := []ClassificationCriterionStatus{{DocumentID: a, Criterion: ScoreEmotion, Label: "joy", Status: "matched", ClassificationRunID: run},
		{DocumentID: b, Criterion: ScoreEmotion, Label: "joy", Status: "unknown"}}
	if !sameClassificationCriteria(first, []ClassificationCriterionStatus{first[1], first[0]}) {
		t.Fatal("same current classifications in different document order were rejected")
	}
	changed := []ClassificationCriterionStatus{first[1], first[0]}
	changed[1].ClassificationRunID = uuid.New()
	if sameClassificationCriteria(first, changed) {
		t.Fatal("new classification revision was accepted")
	}
	if sameClassificationCriteria(first, []ClassificationCriterionStatus{first[0], first[0]}) {
		t.Fatal("duplicate label obscured missing document")
	}
}

func TestClassifiedPassageCapNeverChangesPerCriterionCoverage(t *testing.T) {
	doc, run, segRun, unknown := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	criteria := []ClassificationCriterionStatus{
		{DocumentID: doc, Criterion: ScoreEmotion, Label: "joy", Status: "matched", ClassificationRunID: run, SegmentationRunID: segRun},
		{DocumentID: doc, Criterion: ScoreTheme, Label: "family_life", Status: "matched", ClassificationRunID: run, SegmentationRunID: segRun},
		{DocumentID: unknown, Criterion: ScoreEmotion, Label: "joy", Status: "unknown"},
	}
	documents := []ClassificationStatus{{DocumentID: doc, Status: "matched"}, {DocumentID: unknown, Status: "unknown"}}
	segment := ClassifiedSegment{DocumentID: doc, SegmentID: uuid.New(), ClassificationRunID: run, SegmentationRunID: segRun,
		FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"}}
	read := []ClassifiedDocumentEvidence{{DocumentID: doc, Segments: []ClassifiedSegment{segment}, Limited: true},
		{DocumentID: unknown, Segments: []ClassifiedSegment{{DocumentID: unknown, SegmentID: uuid.New(), Emotions: []string{"joy"}}}}}
	got, err := checkClassifiedPassages(criteria, documents, read)
	if err != nil || len(got) != 1 || !got[0].Limited || got[0].Segments[0].SegmentID != segment.SegmentID {
		t.Fatalf("valid capped excerpt lost or partial unknown leaked: %v %+v", err, got)
	}
	invalid := read[0]
	invalid.Segments = []ClassifiedSegment{segment}
	invalid.Segments[0].ClassificationRunID = uuid.New()
	if _, err = checkClassifiedPassages(criteria, documents, []ClassifiedDocumentEvidence{invalid}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale run accepted", err)
	}
	invalid.Segments[0] = segment
	invalid.Segments[0].Themes = []string{"education_learning"}
	if _, err = checkClassifiedPassages(criteria, documents, []ClassifiedDocumentEvidence{invalid}); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("unsupported label accepted", err)
	}
	if _, err = checkClassifiedPassages(criteria, documents, nil); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("verified match with no excerpt accepted", err)
	}
}
