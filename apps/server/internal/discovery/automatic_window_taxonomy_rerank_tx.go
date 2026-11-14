package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// rankTaxonomyMappingTx is the narrow continuation counterpart to
// rankOriginalTaxonomyOnlyTx. The plan fingerprint is taken ONLY from the
// authenticated, owner-scoped window: a mapping cannot reconstruct the full
// original query. This helper does not accept a client plan, authorize a
// ticket or return a page. Caller must compare its entire order against the
// original saved references in this same repeatable-read transaction.
func rankTaxonomyMappingTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, mapping []taxonomyCursorCriterion,
	originalFingerprint [32]byte, key []byte) ([]originalTaxonomyRank, error) {
	if tx == nil || owner == uuid.Nil || originalFingerprint == ([32]byte{}) {
		return nil, ErrInvalidCandidate
	}
	if err := validateSealedTaxonomyMapping(mapping); err != nil {
		return nil, err
	}
	q := ClassificationCandidateQuery{}
	emotions, themes := []AutomaticTaxonomyCriterion{}, []AutomaticTaxonomyCriterion{}
	seenEmotions, seenThemes := map[string]bool{}, map[string]bool{}
	for _, item := range mapping {
		criterion := AutomaticTaxonomyCriterion{Label: item.Label, Match: item.Match} // no query or requested phrase
		switch item.Kind {
		case ScoreEmotion:
			emotions = append(emotions, criterion)
			if !seenEmotions[item.Label] {
				q.Emotions = append(q.Emotions, item.Label)
				seenEmotions[item.Label] = true
			}
		case ScoreTheme:
			themes = append(themes, criterion)
			if !seenThemes[item.Label] {
				q.Themes = append(q.Themes, item.Label)
				seenThemes[item.Label] = true
			}
		}
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	ids, err := loadCompleteTaxonomyCandidatesTx(ctx, tx, owner, q)
	if err != nil {
		return nil, err
	}
	remaining := maxClassifiedWindowRankRows
	out := make([]originalTaxonomyRank, 0, len(ids))
	for _, document := range ids {
		if remaining == 0 {
			return nil, ErrAutomaticCriteriaUnserved
		}
		state, err := loadCompleteCandidateRankStateTx(ctx, tx, owner, document, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(state.Rows)
		winner, err := selectCompleteTaxonomyWinner(state, emotions, themes)
		if err != nil {
			return nil, err
		}
		witness, err := keyedCompleteRankFingerprint(key, owner, originalFingerprint, state)
		if err != nil {
			return nil, err
		}
		supports, err := winningTaxonomySupport(state, winner.id, mapping)
		if err != nil {
			return nil, err
		}
		out = append(out, originalTaxonomyRank{documentID: document, selectedSegmentID: winner.id,
			segmentationRunID: state.SegmentationRunID, classificationRunID: state.ClassificationRunID,
			exactCategories: winner.exact, adjacentCategories: winner.adjacent, supports: supports, fingerprint: witness})
	}
	sortOriginalTaxonomyRanks(out)
	return out, nil
}
