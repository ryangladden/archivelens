package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// checkCurrentClassifiedExcerptsTx is private groundwork, NEVER a cursor page
// or response. Its caller must have looked up an owner ticket in this SAME
// repeatable-read transaction. It checks ALL saved ordinals, including earlier
// pages, against current document access/metadata and the selected classified
// full-content/citation witnesses and CURRENT complete-run status. It cannot
// verify the ORIGINAL taxonomy labels or ranking state, so must not issue a
// ticket or claim deliverable classified evidence.
func (s PostgresAutomaticWindows) checkCurrentClassifiedExcerptsTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow) ([]StructuredPassageText, error) {
	if tx == nil || window.owner == uuid.Nil || window.personDependent || window.semanticStatus != "not_requested" ||
		window.structuredStatus != "ok" || window.candidateLimited || window.semanticApproximate {
		return nil, ErrAutomaticCriteriaUnserved
	}
	hasClassified := false
	for _, ref := range window.items {
		switch ref.excerptStatus {
		case "metadata_only":
		case "checked_classification":
			hasClassified = true
		default:
			return nil, ErrAutomaticCriteriaUnserved
		}
	}
	if !hasClassified {
		return nil, ErrAutomaticCriteriaUnserved
	}
	if _, err := checkCurrentDocumentsTx(ctx, tx, window, s.FingerprintKey, nil); err != nil {
		return nil, err
	}
	if err := checkCurrentCompleteClassificationTx(ctx, tx, window.owner, window.items); err != nil {
		return nil, err
	}
	texts := make([]StructuredPassageText, 0, len(window.items))
	for ordinal, ref := range window.items {
		if ref.excerptStatus != "checked_classification" {
			continue
		}
		text, err := RecheckSavedClassifiedExcerptWitnessTx(ctx, tx, window.owner, window.id, ordinal, s.FingerprintKey, ref)
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}
	return texts, nil
}
