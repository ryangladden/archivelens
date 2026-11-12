package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type lateBestClassificationChange struct{ calls int }

func (s *lateBestClassificationChange) LoadClassificationStatus(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationStatus, error) {
	s.calls++
	status := "matched"
	if s.calls > 2 {
		status = "unknown"
	}
	out := make([]ClassificationStatus, 0, len(q.DocumentIDs))
	for _, id := range q.DocumentIDs {
		out = append(out, ClassificationStatus{DocumentID: id, Status: status})
	}
	return out, nil
}

type stableBestClassifiedSegments struct{ passage ClassifiedDocumentEvidence }

func (s stableBestClassifiedSegments) LoadClassifiedEvidence(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error) {
	for _, id := range q.DocumentIDs {
		if id == s.passage.DocumentID {
			return []ClassifiedDocumentEvidence{s.passage}, nil
		}
	}
	return nil, nil
}

func TestFusedBestExcerptUsesOnlyRecheckedClassifiedSegmentAndNeverBorrowsANNText(t *testing.T) {
	ctx, user, classified, semantic := context.Background(), uuid.New(), uuid.New(), uuid.New()
	segment := ClassifiedSegment{DocumentID: classified, SegmentID: uuid.New(), ClassificationRunID: windowStubRun,
		SegmentationRunID: windowStubSeg, FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: classified}}, MetadataCriteria: []StructuredMetadataCriterion{},
		Classification: []ClassificationStatus{{DocumentID: classified, Status: "matched"}},
		Criteria:       []ClassificationCriterionStatus{{DocumentID: classified, Criterion: ScoreEmotion, Label: "joy", Status: "matched", ClassificationRunID: windowStubRun, SegmentationRunID: windowStubSeg}},
		Passages:       []ClassifiedDocumentEvidence{{DocumentID: classified, Segments: []ClassifiedSegment{segment}}}}
	q := StructuredWindowRequest{Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	ann := fakeANNCandidate(semantic)
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: semantic}, {DocumentID: classified}},
		Candidates: DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{
			{DocumentID: semantic, ANN: true, ANNReferences: []ANNCandidate{ann}},
			{DocumentID: classified, Structured: true},
		}}}
	refs, err := ReferencesForFusedPassages(fused, w)
	if err != nil {
		t.Fatal(err)
	}
	read := make([]CurrentSegmentSpanRange, 0, len(refs))
	for _, ref := range refs {
		read = append(read, CurrentSegmentSpanRange{SpanRangeReference: ref, FirstOrdinal: 1, LastOrdinal: 2})
	}
	groups, err := GroupCurrentPassageRanges(refs, read)
	if err != nil {
		t.Fatal(err)
	}
	stores := StructuredWindowStores{Status: windowStatusStub{status: "matched"}, Criteria: windowCriteriaStub{status: "matched"},
		Segments: stableBestClassifiedSegments{passage: w.Passages[0]}, PassageText: fixedCitedText{}, Revalidator: windowRecheckStub{}}
	got, err := stores.PrepareFusedBestExcerpts(ctx, user, q, w, fused, groups, nil)
	if err != nil || len(got) != 2 || got[0].Candidate.DocumentID != classified || got[0].Candidate.BestSegmentID != segment.SegmentID ||
		got[0].Excerpt == nil || got[0].Excerpt.Snippet != "normalized excerpt" || len(got[0].Excerpt.Pages) != 1 ||
		got[0].Excerpt.Pages[0] != 2 || got[0].ExcerptStatus != "checked_classification" ||
		got[0].classifiedSource.classificationRunID != segment.ClassificationRunID || got[0].classifiedSource.firstSpanID != segment.FirstSpanID ||
		got[1].Candidate.DocumentID != semantic || got[1].Excerpt != nil || got[1].ExcerptStatus != "ann_excerpt_unavailable" {
		t.Fatalf("classified best passage or explicit unavailable ANN excerpt lost: %+v %v", got, err)
	}
	late := &lateBestClassificationChange{}
	stores.Status = late
	annSource := &ANNExcerptSource{Reader: &checkedANNTextStub{}, Query: ANNQuery{Embedding: testANNEmbedding(768)}}
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, q, w, fused, groups, annSource); !errors.Is(err, ErrStructuredEvidenceChanged) || len(out) != 0 || late.calls != 3 {
		t.Fatal("classification changed during ANN excerpt read but old classified passage escaped", err, out, late.calls)
	}
	stores.Status = windowStatusStub{status: "matched"}
	stores.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, q, w, fused, groups, nil); !errors.Is(err, ErrStructuredEvidenceChanged) || len(out) > 0 {
		t.Fatal("revoked document escaped text preparation", err, out)
	}
	stores.Revalidator = windowRecheckStub{}
	stores.PassageText = nil
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, q, w, fused, groups, nil); !errors.Is(err, ErrStructuredEvidenceUnavailable) || len(out) > 0 {
		t.Fatal("missing excerpt reader became empty passage", err, out)
	}
}

func TestFusedBestExcerptMetadataOnlyNeverInventsText(t *testing.T) {
	id := uuid.New()
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: id}}, MetadataCriteria: []StructuredMetadataCriterion{}}
	criteria, err := EvaluateStructuredRoleMetadata(w.Evidence[0], q, q.Metadata, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.MetadataCriteria = criteria
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{w.Evidence[0]}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: id, Structured: true}}}}
	stores := StructuredWindowStores{Revalidator: windowRecheckStub{}}
	got, err := stores.PrepareFusedBestExcerpts(context.Background(), uuid.New(), q, w, fused, nil, nil)
	if err != nil || len(got) != 1 || got[0].Excerpt != nil || got[0].ExcerptStatus != "metadata_only" || got[0].Candidate.BestSegmentID != uuid.Nil {
		t.Fatal("metadata-only document gained a snippet or page", err, got)
	}
}
