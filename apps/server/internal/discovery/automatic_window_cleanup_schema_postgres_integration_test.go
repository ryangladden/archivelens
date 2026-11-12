package discovery

import (
	"errors"
	"testing"
)

func TestPostgresWindowCleanupRequiresCompleteMigratedSchema(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	if err := VerifyWindowCleanupSchema(ctx, db); err != nil {
		t.Fatal("real migrated schema rejected", err)
	}
	if err := VerifyWindowCleanupSchema(ctx, nil); !errors.Is(err, ErrWindowCleanupSchemaUnavailable) {
		t.Fatal("missing pool accepted", err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE discovery_result_window_cursors`); err != nil {
		t.Fatal(err)
	}
	if err := VerifyWindowCleanupSchema(ctx, db); !errors.Is(err, ErrWindowCleanupSchemaUnavailable) {
		t.Fatal("schema check fell through to another schema's cursor table", err)
	}
	if _, err := db.Exec(ctx, `CREATE VIEW discovery_result_window_cursors AS SELECT 1 AS placeholder`); err != nil {
		t.Fatal(err)
	}
	if err := VerifyWindowCleanupSchema(ctx, db); !errors.Is(err, ErrWindowCleanupSchemaUnavailable) {
		t.Fatal("view was accepted as a migrated cursor table", err)
	}
}
