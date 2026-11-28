package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// checkCurrentCompleteClassificationTx uses the SAME permission-scoped,
// current-run completeness predicate as the independent classification status
// source. Both matched and not_matched indicate a complete current run here;
// an unknown/missing result is never a nonmatch. No requested labels are
// available from a cursor, so this does NOT reconstruct original taxonomy
// checks or rank, and cannot authorize a public card. The same conservative
// 512-segment creation bound must also hold on continuation.
func checkCurrentCompleteClassificationTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, items []automaticWindowItemRef) error {
	if tx == nil || owner == uuid.Nil || len(items) == 0 || len(items) > MaxStructuredDocuments {
		return ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, 0, len(items))
	expected := make(map[uuid.UUID]classifiedSourceReference, len(items))
	for _, ref := range items {
		if ref.excerptStatus != "checked_classification" {
			continue
		}
		if ref.documentID == uuid.Nil || !ref.classifiedSource.complete() || expected[ref.documentID].complete() {
			return ErrStructuredEvidenceChanged
		}
		ids = append(ids, ref.documentID)
		expected[ref.documentID] = ref.classifiedSource
	}
	if len(ids) == 0 {
		return ErrAutomaticCriteriaUnserved
	}
	rows, err := tx.Query(ctx, classificationStatusRelation+`
  SELECT status_relation.id,status_relation.classification_run_id,status_relation.segmentation_run_id,
    status_relation.status,run.expected_segment_count
  FROM status_relation LEFT JOIN classification_runs run ON run.id=status_relation.classification_run_id
  WHERE status_relation.id=ANY($2::uuid[]) ORDER BY status_relation.id LIMIT $8`,
		owner, ids, false, []string{}, false, []string{}, false, MaxStructuredDocuments, false, nil, nil, false)
	if err != nil {
		return diagnostics.At(err)
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for rows.Next() {
		var doc uuid.UUID
		var run, segmentation *uuid.UUID
		var status string
		var segmentCount *int
		if err = rows.Scan(&doc, &run, &segmentation, &status, &segmentCount); err != nil {
			break
		}
		original, ok := expected[doc]
		if !ok || seen[doc] || run == nil || segmentation == nil || segmentCount == nil ||
			*segmentCount < 1 || *segmentCount > maxClassifiedWindowRunSegments || *run != original.classificationRunID ||
			*segmentation != original.segmentationRunID || status != "matched" && status != "not_matched" {
			err = ErrStructuredEvidenceChanged
			break
		}
		seen[doc] = true
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if err == ErrStructuredEvidenceChanged {
			return err
		}
		return diagnostics.At(err)
	}
	if len(seen) != len(ids) {
		return ErrStructuredEvidenceChanged
	}
	return nil
}
