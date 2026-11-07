package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestClassifiedEvidenceRequiresBoundedDeployedLabelsAndIDs(t *testing.T) {
	id, user := uuid.New(), uuid.New()
	store := PostgresClassifiedEvidence{}
	for _, q := range []ClassificationEvidenceQuery{
		{}, {DocumentIDs: []uuid.UUID{id}},
		{DocumentIDs: []uuid.UUID{uuid.Nil}, Emotions: []string{"joy"}},
		{DocumentIDs: []uuid.UUID{id, id}, Emotions: []string{"joy"}},
		{DocumentIDs: []uuid.UUID{id}, Emotions: []string{"unknown"}},
		{DocumentIDs: []uuid.UUID{id}, Emotions: []string{"joy", "joy"}},
		{DocumentIDs: []uuid.UUID{id}, Themes: []string{"unknown"}},
		{DocumentIDs: make([]uuid.UUID, MaxStructuredDocuments+1), Themes: []string{"family_life"}},
	} {
		if _, err := store.LoadClassifiedEvidence(context.Background(), user, q); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatalf("untrusted label or IDs were accepted: %+v %v", q, err)
		}
		if _, err := store.LoadClassificationCriteria(context.Background(), user, q); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatalf("invalid per-label query accepted: %+v %v", q, err)
		}
		if _, err := store.LoadClassificationStatus(context.Background(), user, q); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatalf("untrusted classification status input accepted: %+v %v", q, err)
		}
		if _, err := store.FilterCurrentClassifiedCandidates(context.Background(), user, q); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatalf("untrusted candidate filter input accepted: %+v %v", q, err)
		}
	}
	for _, bad := range []ClassificationCandidateQuery{{}, {Emotions: []string{"not_a_label"}}, {Emotions: []string{"joy", "joy"}}} {
		if _, err := store.FindClassificationCandidates(context.Background(), user, bad); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatalf("untrusted standalone taxonomy candidate input accepted: %+v %v", bad, err)
		}
	}
	if _, err := store.FindClassificationCandidates(context.Background(), user, ClassificationCandidateQuery{Emotions: []string{"joy"}}); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("standalone taxonomy source unavailable was reported as user error")
	}
	q := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{id}, Emotions: []string{"joy"}, Themes: []string{"family_life"}}
	if _, err := store.LoadClassifiedEvidence(context.Background(), uuid.Nil, q); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing user accepted")
	}
	if _, err := store.LoadClassifiedEvidence(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("unavailable store reported a user error")
	}
	if _, err := store.LoadClassificationCriteria(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("per-label status returned a false nonmatch when unavailable")
	}
	if _, err := store.LoadClassificationStatus(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("unavailable classification status store reported a user error")
	}
}
