package discovery

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// checkOriginalTaxonomyWithPlanTx is PRIVATE proof only when a trusted copy of
// the ORIGINAL validated plan is supplied to an owner-scoped ticket read in
// this SAME repeatable-read transaction. It reruns the entire eligible set and
// ordered winners, refusing additions, removals, changed ranks and budgets.
// A ticket ALONE does not contain the plan. This helper does not persist that
// plan, invalidate a changed window, or authorize a browser cursor response.
func (s PostgresAutomaticWindows) checkOriginalTaxonomyWithPlanTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow, plan AutomaticCriteriaPlan) error {
	if tx == nil || window.owner == uuid.Nil || len(window.queryFingerprint) != 32 || len(window.items) == 0 ||
		len(window.items) > MaxStructuredDocuments || !window.taxonomyDependent || window.personDependent ||
		window.semanticStatus != "not_requested" || window.structuredStatus != "ok" || window.candidateLimited || window.semanticApproximate {
		return ErrAutomaticCriteriaUnserved
	}
	fingerprint, err := fingerprintAutomaticWindow(window.owner, plan, nil, s.FingerprintKey)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(fingerprint, window.queryFingerprint) != 1 {
		// A caller-supplied wrong plan must not invalidate a valid window.
		return ErrAutomaticWindowInvalid
	}
	current, err := rankOriginalTaxonomyOnlyTx(ctx, tx, window.owner, plan, s.FingerprintKey)
	if err != nil {
		return err
	}
	if len(current) != len(window.items) {
		return ErrStructuredEvidenceChanged
	}
	for ordinal, rank := range current {
		ref := window.items[ordinal]
		if rank.documentID != ref.documentID || rank.selectedSegmentID != ref.bestSegmentID ||
			rank.segmentationRunID != ref.classifiedSource.segmentationRunID || rank.classificationRunID != ref.classifiedSource.classificationRunID ||
			ref.classifiedRankFingerprint == ([32]byte{}) || subtle.ConstantTimeCompare(rank.fingerprint[:], ref.classifiedRankFingerprint[:]) != 1 {
			return ErrStructuredEvidenceChanged
		}
	}
	return s.checkSavedOriginalTaxonomyEvidenceTx(ctx, tx, window)
}
