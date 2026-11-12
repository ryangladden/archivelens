package discovery

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type changingCitedSegments struct {
	before, after ClassifiedDocumentEvidence
	calls         int
}

func (s *changingCitedSegments) LoadClassifiedEvidence(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error) {
	s.calls++
	if s.calls > 1 {
		return []ClassifiedDocumentEvidence{s.after}, nil
	}
	return []ClassifiedDocumentEvidence{s.before}, nil
}

type fixedCitedText struct{}

func (fixedCitedText) LoadStructuredPassageTexts(_ context.Context, _ uuid.UUID, segments []ClassifiedSegment) ([]StructuredPassageText, error) {
	out := make([]StructuredPassageText, 0, len(segments))
	for _, segment := range segments {
		out = append(out, StructuredPassageText{DocumentID: segment.DocumentID, SegmentID: segment.SegmentID, Snippet: "normalized excerpt", Pages: []int{2}, contentDigest: sha256.Sum256([]byte("normalized excerpt"))})
	}
	return out, nil
}

func TestPreparedDeliveryRejectsChangedCitedSegmentWithinStillMatchedRun(t *testing.T) {
	ctx, user, doc, run, segRun := context.Background(), uuid.New(), uuid.New(), windowStubRun, windowStubSeg
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	original := ClassifiedSegment{DocumentID: doc, SegmentID: uuid.New(), ClassificationRunID: run, SegmentationRunID: segRun, FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"}}
	changed := original
	changed.SegmentID = uuid.New()
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: doc, DocumentType: "letter"}},
		Classification: []ClassificationStatus{{DocumentID: doc, Status: "matched"}},
		Criteria:       []ClassificationCriterionStatus{{DocumentID: doc, Criterion: ScoreEmotion, Label: "joy", Status: "matched", ClassificationRunID: run, SegmentationRunID: segRun}},
		Passages:       []ClassifiedDocumentEvidence{{DocumentID: doc, Segments: []ClassifiedSegment{original}}}}
	assessed, err := EvaluateStructuredMetadata(w.Evidence[0], q.Metadata, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.MetadataCriteria = assessed
	if _, err := ExplainStructuredWindow(q, w); err != nil {
		t.Fatal("initial classified window invalid", err)
	}
	segments := &changingCitedSegments{before: w.Passages[0], after: ClassifiedDocumentEvidence{DocumentID: doc, Segments: []ClassifiedSegment{changed}}}
	stores := StructuredWindowStores{Status: windowStatusStub{status: "matched"}, Criteria: windowCriteriaStub{status: "matched"},
		Segments: segments, PassageText: fixedCitedText{}, Revalidator: windowRecheckStub{}}
	// The second segment can carry the same current run and label: complete
	// per-document classification stays matched while the cited passage moves.
	// The change must not turn the earlier excerpt into verified passage evidence.
	window, err := stores.PrepareStructuredDelivery(ctx, user, q, w)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(window.Documents) != 0 || segments.calls != 2 {
		t.Fatal("obsolete classified segment survived final excerpt checks", window, err)
	}
}

type revokeAtFinalSelection struct{ calls int }

func (s *revokeAtFinalSelection) CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error) {
	s.calls++
	return s.calls < 5, nil
}

type advancingStatusStore struct{ calls int }

func (s *advancingStatusStore) LoadClassificationStatus(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationStatus, error) {
	s.calls++
	status := "not_matched"
	if s.calls > 1 {
		status = "unknown"
	}
	out := make([]ClassificationStatus, 0, len(q.DocumentIDs))
	for _, id := range q.DocumentIDs {
		out = append(out, ClassificationStatus{DocumentID: id, Status: status})
	}
	return out, nil
}

func TestPreparedDeliveryRejectsLateClassificationChangeAfterMetadataRead(t *testing.T) {
	ctx, user, doc := context.Background(), uuid.New(), uuid.New()
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	stores := StructuredWindowStores{Metadata: windowMetadataStub{ids: []uuid.UUID{doc}}, Taxonomy: windowTaxonomyStub{},
		Status: windowStatusStub{status: "not_matched"}, Criteria: windowCriteriaStub{status: "not_matched"}, Segments: windowSegmentsStub{},
		Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}}
	w, err := stores.Load(ctx, user, q)
	if err != nil || len(w.Evidence) != 1 || len(w.Passages) != 0 {
		t.Fatal("complete nonmatch fixture failed", err)
	}
	changing := &advancingStatusStore{}
	stores.Status = changing
	out, err := stores.PrepareStructuredDelivery(ctx, user, q, w)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(out.Documents) != 0 || changing.calls != 2 {
		t.Fatal("late classification revision escaped final prepared-delivery check", out, err)
	}
}

func TestPreparedDeliveryRechecksSelectedAliasAfterOtherReads(t *testing.T) {
	user, doc, author := uuid.New(), uuid.New(), uuid.New()
	selection := &revokeAtFinalSelection{}
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{AuthorID: author, AuthorName: "Private Author"}}
	stores := StructuredWindowStores{Metadata: windowMetadataStub{ids: []uuid.UUID{doc}}, Evidence: windowEvidenceStub{},
		Revalidator: windowRecheckStub{}, Persons: selection}
	w, err := stores.Load(context.Background(), user, q)
	if err != nil || selection.calls != 2 || len(w.Evidence) != 1 {
		t.Fatal("initial selected alias validation missing", err)
	}
	prepared, err := stores.PrepareStructuredDelivery(context.Background(), user, q, w)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(prepared.Documents) != 0 || selection.calls != 5 {
		t.Fatal("last alias revocation did not suppress all prepared documents", prepared, err)
	}
}
