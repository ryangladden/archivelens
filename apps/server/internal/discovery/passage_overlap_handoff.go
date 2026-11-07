package discovery

import (
	"context"

	"github.com/google/uuid"
)

// LoadFusedPassageOverlap groups only the bounded segments from a separately
// rechecked candidate fusion and compatible structured window. The supplied
// store independently rechecks current authorized span ordinals. Metadata-only
// queries can have no passages; that never invents a snippet or page target.
// The output is internal geometry, NOT a public response or a calibrated score.
func LoadFusedPassageOverlap(ctx context.Context, user uuid.UUID, fused FusedCandidateEvidence,
	structured StructuredWindow, store CurrentSpanRangeStore) ([]PassageOverlapGroup, error) {
	if user == uuid.Nil || store == nil {
		return nil, ErrInvalidCandidate
	}
	refs, err := ReferencesForFusedPassages(fused, structured)
	if err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return []PassageOverlapGroup{}, nil
	}
	ranges, err := store.LoadCurrentSegmentSpanRanges(ctx, user, refs)
	if err != nil {
		return nil, err
	}
	return GroupCurrentPassageRanges(refs, ranges)
}
