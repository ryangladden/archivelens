package discovery

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// checkSavedOriginalTaxonomyEvidenceTx is PRIVATE equality groundwork for
// saved, previously checked ordinals. Its caller must obtain window by an
// owner-scoped ticket lookup in this SAME repeatable-read transaction. It
// returns no text or ticket, does not delete changed windows, and is NOT a
// classified cursor/page authorization: the original criterion mapping is
// not stored, so this cannot detect newly eligible documents outside the
// saved set or prove current document ranking against them.
func (s PostgresAutomaticWindows) checkSavedOriginalTaxonomyEvidenceTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow) error {
	if tx == nil || window.owner == uuid.Nil || window.id == uuid.Nil || len(window.queryFingerprint) != 32 ||
		len(window.items) == 0 || len(window.items) > MaxStructuredDocuments || !window.taxonomyDependent || window.personDependent ||
		window.semanticStatus != "not_requested" || window.structuredStatus != "ok" || window.candidateLimited || window.semanticApproximate {
		return ErrAutomaticCriteriaUnserved
	}
	var planFingerprint [32]byte
	copy(planFingerprint[:], window.queryFingerprint)
	sources := make([]ClassifiedSegment, 0, len(window.items))
	for _, ref := range window.items {
		if ref.documentID == uuid.Nil || ref.bestSegmentID == uuid.Nil || ref.excerptStatus != "checked_classification" ||
			!ref.classifiedSource.complete() || ref.classifiedRankFingerprint == ([32]byte{}) {
			return ErrAutomaticCriteriaUnserved
		}
		sources = append(sources, ClassifiedSegment{DocumentID: ref.documentID, SegmentID: ref.bestSegmentID,
			ClassificationRunID: ref.classifiedSource.classificationRunID, SegmentationRunID: ref.classifiedSource.segmentationRunID,
			FirstSpanID: ref.classifiedSource.firstSpanID, LastSpanID: ref.classifiedSource.lastSpanID})
	}
	if _, err := s.checkCurrentClassifiedExcerptsTx(ctx, tx, window); err != nil {
		return err
	}
	states, err := loadCompleteRankStatesTx(ctx, tx, window.owner, sources, maxClassifiedWindowRankRows)
	if err != nil {
		return err
	}
	for ordinal, state := range states {
		current, err := keyedCompleteRankFingerprint(s.FingerprintKey, window.owner, planFingerprint, state)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(current[:], window.items[ordinal].classifiedRankFingerprint[:]) != 1 {
			return ErrStructuredEvidenceChanged
		}
	}
	return nil
}
