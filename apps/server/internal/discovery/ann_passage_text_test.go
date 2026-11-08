package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestANNPassageTextRejectsUnverifiedProfilesAndDuplicateSources(t *testing.T) {
	candidate := fakeANNCandidate(uuid.New())
	store := PostgresANNPassageText{}
	q := ANNQuery{Embedding: testANNEmbedding(768)}
	if _, err := store.LoadANNPassageTexts(context.Background(), uuid.New(), q, []ANNCandidate{candidate, candidate}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("duplicate ANN segment accepted before permission read", err)
	}
	if _, err := store.LoadANNPassageTexts(context.Background(), uuid.New(), q, []ANNCandidate{candidate}); !errors.Is(err, ErrANNUnavailable) {
		t.Fatal("unavailable source became empty excerpt", err)
	}
	q.Embedding.Metric = "dot"
	if _, err := store.LoadANNPassageTexts(context.Background(), uuid.New(), q, []ANNCandidate{candidate}); !errors.Is(err, ErrANNUnavailable) {
		t.Fatal("wrong embedding metric accepted", err)
	}
}
