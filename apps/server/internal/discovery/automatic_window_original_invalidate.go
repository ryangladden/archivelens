package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// checkOriginalTaxonomyAndInvalidate is a PRIVATE, non-delivering operation.
// It is useful only to callers holding the validated original plan; a ticket
// alone is not enough. No metadata, excerpt, result, or next ticket escapes.
// Only a real evidence change after owner/ticket/plan verification removes
// the whole window (and cascades its tickets). Wrong plans, unsupported shapes
// and infrastructure failures must never delete an otherwise valid window.
func (s PostgresAutomaticWindows) checkOriginalTaxonomyAndInvalidate(ctx context.Context, owner uuid.UUID, ticket string, plan AutomaticCriteriaPlan) error {
	if s.DB == nil || owner == uuid.Nil {
		return ErrAutomaticWindowInvalid
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	window, err := s.lookupWindowTx(ctx, tx, owner, ticket)
	if err != nil {
		return err
	}
	err = s.checkOriginalTaxonomyWithPlanTx(ctx, tx, window, plan)
	if errors.Is(err, ErrStructuredEvidenceChanged) {
		deleted, deleteErr := tx.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1 AND user_id=$2`, window.id, owner)
		if deleteErr != nil {
			return diagnostics.At(deleteErr)
		}
		if deleted.RowsAffected() != 1 {
			return ErrAutomaticWindowInvalid
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return diagnostics.At(commitErr)
		}
		return ErrStructuredEvidenceChanged
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return diagnostics.At(err)
	}
	return nil
}
