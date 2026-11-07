package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type windowMetadataStub struct {
	ids []uuid.UUID
	err error
}

func (s windowMetadataStub) FindStructuredCandidates(context.Context, uuid.UUID, StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	return CandidateSelection[uuid.UUID]{Items: s.ids}, s.err
}

type windowTaxonomyStub struct {
	ids []uuid.UUID
	err error
}

func (s windowTaxonomyStub) FindClassificationCandidates(context.Context, uuid.UUID, ClassificationCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	return CandidateSelection[uuid.UUID]{Items: s.ids}, s.err
}

type windowEvidenceStub struct{}

func (windowEvidenceStub) LoadStructuredEvidence(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]StructuredEvidence, error) {
	out := []StructuredEvidence{}
	for _, id := range ids {
		out = append(out, StructuredEvidence{DocumentID: id})
	}
	return out, nil
}

type windowRecheckStub struct{ err error }

func (s windowRecheckStub) RevalidateStructuredEvidence(context.Context, uuid.UUID, []StructuredEvidence) error {
	return s.err
}

type windowDelayedRecheck struct{ calls int }

func (s *windowDelayedRecheck) RevalidateStructuredEvidence(context.Context, uuid.UUID, []StructuredEvidence) error {
	s.calls++
	if s.calls >= 2 {
		return ErrStructuredEvidenceChanged
	}
	return nil
}

type windowStatusStub struct{ status string }

func (s windowStatusStub) LoadClassificationStatus(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationStatus, error) {
	out := []ClassificationStatus{}
	for _, id := range q.DocumentIDs {
		out = append(out, ClassificationStatus{DocumentID: id, Status: s.status})
	}
	return out, nil
}

var windowStubRun = uuid.MustParse("10000000-0000-0000-0000-000000000001")
var windowStubSeg = uuid.MustParse("10000000-0000-0000-0000-000000000002")

type windowCriteriaStub struct {
	status string
	omit   bool
	calls  *int // simulate a run changing after the passage read
}

func (s windowCriteriaStub) LoadClassificationCriteria(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationCriterionStatus, error) {
	out := []ClassificationCriterionStatus{}
	run := windowStubRun
	if s.calls != nil {
		(*s.calls)++
		if *s.calls > 1 {
			run = uuid.MustParse("10000000-0000-0000-0000-000000000003")
		}
	}
	for _, id := range q.DocumentIDs {
		for _, label := range q.Emotions {
			out = append(out, ClassificationCriterionStatus{DocumentID: id, Criterion: ScoreEmotion, Label: label, Status: s.status, ClassificationRunID: run, SegmentationRunID: windowStubSeg})
		}
		for _, label := range q.Themes {
			out = append(out, ClassificationCriterionStatus{DocumentID: id, Criterion: ScoreTheme, Label: label, Status: s.status, ClassificationRunID: run, SegmentationRunID: windowStubSeg})
		}
	}
	if s.omit && len(out) > 0 {
		out = out[1:]
	}
	return out, nil
}

type windowSegmentsStub struct {
	wrongRun bool
	err      error
}

func (s windowSegmentsStub) LoadClassifiedEvidence(_ context.Context, _ uuid.UUID, q ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := []ClassifiedDocumentEvidence{}
	for _, id := range q.DocumentIDs {
		run := windowStubRun
		if s.wrongRun {
			run = uuid.New()
		}
		segment := ClassifiedSegment{DocumentID: id, SegmentID: uuid.New(), ClassificationRunID: run,
			SegmentationRunID: windowStubSeg, FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: q.Emotions, Themes: q.Themes}
		out = append(out, ClassifiedDocumentEvidence{DocumentID: id, Segments: []ClassifiedSegment{segment}})
	}
	return out, nil
}

type windowDelayedPersonRevocation struct{ calls int }

func (s *windowDelayedPersonRevocation) CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error) {
	s.calls++
	return s.calls == 1, nil
}

type windowPersonStub struct{ allowed bool }

func (s windowPersonStub) CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error) {
	return s.allowed, nil
}

func TestStructuredWindowLoaderRechecksSourcesAndNeverSilentlyDropsFailures(t *testing.T) {
	user, metaID, classID, person := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	failure := errors.New("internal source failed")
	base := StructuredWindowStores{Metadata: windowMetadataStub{ids: []uuid.UUID{metaID}}, Taxonomy: windowTaxonomyStub{ids: []uuid.UUID{classID}},
		Status: windowStatusStub{status: "matched"}, Criteria: windowCriteriaStub{status: "matched"}, Segments: windowSegmentsStub{}, Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}
	request := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{AuthorID: person, AuthorName: "Private"}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	result, err := base.Load(context.Background(), user, request)
	if err != nil || len(result.Evidence) != 2 || len(result.Classification) != 2 || len(result.Criteria) != 2 || len(result.Passages) != 2 || result.MetadataUnavailable || result.ClassificationUnavailable {
		t.Fatalf("valid independent windows not assembled: %+v %v", result, err)
	}
	calls := 0
	base.Criteria = windowCriteriaStub{status: "matched", calls: &calls}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("post-passage revision survived final criterion recheck", err)
	}
	base.Criteria = windowCriteriaStub{status: "matched"}
	base.Revalidator = &windowDelayedRecheck{}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("document revocation during taxonomy read survived last recheck", err)
	}
	base.Revalidator = windowRecheckStub{}
	base.Persons = &windowDelayedPersonRevocation{}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("alias revoked after first selection check survived last recheck", err)
	}
	base.Persons = windowPersonStub{allowed: true}
	base.Segments = windowSegmentsStub{wrongRun: true}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("old-run passage accepted with current status", err)
	}
	base.Segments = windowSegmentsStub{}
	base.Criteria = windowCriteriaStub{status: "unknown"}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("inconsistent per-label classification accepted", err)
	}
	base.Criteria = windowCriteriaStub{status: "matched", omit: true}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("missing per-label evidence became a nonmatch", err)
	}
	base.Criteria = windowCriteriaStub{status: "matched"}
	base.Status = windowStatusStub{status: "unknown"}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale classification counted as verified", err)
	}
	base.Status = windowStatusStub{status: "matched"}
	base.Persons = windowPersonStub{allowed: false}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked private name survived final check", err)
	}
	base.Persons = windowPersonStub{allowed: true}
	base.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked document survived final recheck", err)
	}
	base.Revalidator = windowRecheckStub{}
	base.Taxonomy = windowTaxonomyStub{err: failure}
	result, err = base.Load(context.Background(), user, request)
	_, cause := result.SourceCauses()
	if err != nil || !result.ClassificationUnavailable || !errors.Is(cause, failure) || len(result.Evidence) != 1 || len(result.Classification) != 0 {
		t.Fatalf("one-lane failure misreported as complete: %+v %v", result, err)
	}
	base.Metadata = windowMetadataStub{err: failure}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrStructuredEvidenceUnavailable) || !errors.Is(err, failure) {
		t.Fatal("both failed lanes did not preserve cause", err)
	}
	base.Metadata = windowMetadataStub{ids: []uuid.UUID{metaID}}
	request.Taxonomy = &ClassificationCandidateQuery{Emotions: []string{"joy"}, Date: &DateIntent{Before: ptrWindow("1970")}}
	if _, err = base.Load(context.Background(), user, request); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("mismatched reviewed dates accepted", err)
	}
}
func ptrWindow(s string) *string { return &s }
