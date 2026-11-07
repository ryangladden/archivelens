package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestStructuredEvidenceRejectsUnboundedOrUnscopedIDsBeforeDatabase(t *testing.T) {
	store := PostgresStructuredEvidence{}
	if err := store.RevalidateStructuredEvidence(context.Background(), uuid.New(), nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("empty revalidation accepted", err)
	}
	if err := store.RevalidateStructuredEvidence(context.Background(), uuid.Nil, []StructuredEvidence{{DocumentID: uuid.New()}}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unscoped revalidation accepted", err)
	}
	user, id := uuid.New(), uuid.New()
	for _, item := range []struct {
		user uuid.UUID
		ids  []uuid.UUID
	}{
		{uuid.Nil, []uuid.UUID{id}},
		{user, nil},
		{user, []uuid.UUID{uuid.Nil}},
		{user, []uuid.UUID{id, id}},
		{user, make([]uuid.UUID, MaxStructuredDocuments+1)},
	} {
		if _, err := store.LoadStructuredEvidence(context.Background(), item.user, item.ids); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatal("invalid request reached the database")
		}
	}
	if _, err := store.LoadStructuredEvidence(context.Background(), user, []uuid.UUID{id}); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("missing store was misclassified as invalid user input")
	}
}
