package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// capturePrivateRankWitnessesTx checks selected taxonomy-only passages against
// whole current runs and computes keyed, in-memory witnesses for the entire
// classified order. This is a candidate for the ORIGINAL ranking transaction,
// not a cursor-creation/read shortcut: calling it later would bless a changed
// rank. It does not persist to 000037, establish document-level ordering or
// grant a response. A caller must bind the validated plan fingerprint to the
// actual ranking decision in this same transaction before using these bytes.
func capturePrivateRankWitnessesTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, key []byte, planFingerprint [32]byte,
	sources []ClassifiedSegment, emotions, themes []AutomaticTaxonomyCriterion, budget int) ([][32]byte, error) {
	states, err := loadCompleteRankStatesTx(ctx, tx, owner, sources, budget)
	if err != nil {
		return nil, err
	}
	witnesses := make([][32]byte, 0, len(states))
	for index, state := range states {
		if err := checkCompleteTaxonomyWinner(state, sources[index].SegmentID, emotions, themes); err != nil {
			return nil, err
		}
		fingerprint, err := keyedCompleteRankFingerprint(key, owner, planFingerprint, state)
		if err != nil {
			return nil, err
		}
		witnesses = append(witnesses, fingerprint)
	}
	return witnesses, nil
}
