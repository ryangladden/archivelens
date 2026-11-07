package discovery

import (
	"context"
	"errors"
	"reflect"

	"github.com/google/uuid"
)

var ErrStructuredEvidenceChanged = errors.New("structured evidence changed")

// RevalidateStructuredEvidence compares an entire authorized evidence window
// against a fresh, internally consistent read snapshot. It fails closed if a
// document, visible Person/edge, or document revision changed. A later public
// response must ALSO recheck selected private aliases and current taxonomy
// classification status; this method alone is not a search grant.
func (s PostgresStructuredEvidence) RevalidateStructuredEvidence(ctx context.Context, user uuid.UUID, expected []StructuredEvidence) error {
	if user == uuid.Nil || len(expected) == 0 || len(expected) > MaxStructuredDocuments {
		return ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, 0, len(expected))
	for _, item := range expected {
		ids = append(ids, item.DocumentID)
	}
	current, err := s.LoadStructuredEvidence(ctx, user, ids)
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]StructuredEvidence, len(current))
	for _, item := range current {
		byID[item.DocumentID] = item
	}
	if len(current) != len(expected) {
		return ErrStructuredEvidenceChanged
	}
	for _, item := range expected {
		fresh, ok := byID[item.DocumentID]
		if !ok || !reflect.DeepEqual(item, fresh) {
			return ErrStructuredEvidenceChanged
		}
	}
	return nil
}
