package discovery

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// ErrWindowCleanupSchemaUnavailable is an operator configuration failure, not
// a failed or empty search. Taxonomy-search startup requires this check when
// both default-off flags are explicitly enabled.
var ErrWindowCleanupSchemaUnavailable = errors.New("Discovery result-window migration is required for cleanup")

// VerifyWindowCleanupSchema prevents an explicitly enabled maintenance loop
// (required by taxonomy search) from silently failing every interval on a
// database without migration 000034.
// It uses the current search_path, so isolated-schema tests do not touch the
// development public schema. Other migrations remain the operator's duty.
func VerifyWindowCleanupSchema(ctx context.Context, db *pgxpool.Pool) error {
	if db == nil {
		return ErrWindowCleanupSchemaUnavailable
	}
	var count int
	err := db.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname=current_schema() AND c.relkind='r' AND c.relname IN
  ('discovery_result_windows','discovery_result_window_items','discovery_result_window_cursors')`).Scan(&count)
	if err != nil {
		return diagnostics.At(err)
	}
	if count != 3 {
		return ErrWindowCleanupSchemaUnavailable
	}
	return nil
}
