package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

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
