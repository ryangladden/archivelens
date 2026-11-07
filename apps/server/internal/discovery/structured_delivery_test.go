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
