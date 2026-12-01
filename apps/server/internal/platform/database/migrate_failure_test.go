package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	"github.com/ryangladden/archivelens/apps/server/migrations"
)

type failureConn struct {
	phase      string
	closed     bool
	rolledBack bool
}

func (c *failureConn) Close(context.Context) error { c.closed = true; return nil }
func (c *failureConn) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	if c.phase == "lock" && strings.Contains(sql, "pg_advisory_lock") {
		return pgconn.CommandTag{}, secretPGError()
	}
	return pgconn.CommandTag{}, nil
}
func (c *failureConn) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if c.phase == "state" && strings.Contains(sql, "to_regclass") {
		return testRow{err: secretPGError()}
	}
	if strings.Contains(sql, "to_regclass") {
		return testRow{history: c.phase != "schema"}
	}
	if c.phase == "schema" && strings.Contains(sql, "pg_tables") {
		return testRow{count: 1}
	}
	return testRow{}
}
func (c *failureConn) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	if c.phase == "history" {
		return nil, secretPGError()
	}
	return &testRows{}, nil
}
func (c *failureConn) Begin(context.Context) (pgx.Tx, error) { return &testTx{conn: c}, nil }

type testRow struct {
	history bool
	count   int
	err     error
}

func (r testRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) == 2 {
		*(dest[0].(*bool)) = r.history
		*(dest[1].(*bool)) = false
	} else {
		*(dest[0].(*int)) = r.count
	}
	return nil
}

type testRows struct{ pgx.Rows }

func (*testRows) Next() bool { return false }
func (*testRows) Err() error { return nil }
func (*testRows) Close()     {}

type testTx struct {
	pgx.Tx
	conn *failureConn
}

func (tx *testTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	if tx.conn.phase == "execute" && strings.Contains(sql, "CREATE TABLE") {
		return pgconn.CommandTag{}, secretPGError()
	}
	return pgconn.CommandTag{}, nil
}
func (tx *testTx) Commit(context.Context) error {
	if tx.conn.phase == "commit" {
		return secretPGError()
	}
	return nil
}
func (tx *testTx) Rollback(context.Context) error { tx.conn.rolledBack = true; return nil }
func secretPGError() error {
	return &pgconn.PgError{Code: "08006", Message: "private connection details and SELECT secret"}
}
func TestMigrationFailureBoundariesRetainCausesAndFailClosed(t *testing.T) {
	for _, tc := range []struct {
		phase, operation, category string
		version                    int
		rollback                   bool
	}{
		{"connect", "connect_migration_database", "database_unavailable", 0, false},
		{"lock", "lock_migration_database", "database_unavailable", 0, false},
		{"state", "inspect_migration_state", "database_unavailable", 0, false},
		{"history", "read_migration_history", "database_unavailable", 0, false},
		{"schema", "verify_migration_schema", "schema_refusal", 0, false},
		{"execute", "execute_migration", "migration_execution_failed", 1, true},
		{"commit", "commit_migration", "commit_uncertain", 1, false},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			conn := &failureConn{phase: tc.phase}
			err := migrateWithConnect(context.Background(), "postgres://secret", []migrations.Migration{{Version: 1, Name: "000001_test.up.sql", SQL: "CREATE TABLE test (id int)", Checksum: "test"}}, func(context.Context, string) (migrationConn, error) {
				if tc.phase == "connect" {
					return nil, secretPGError()
				}
				return conn, nil
			})
			var failure *MigrationFailure
			var pg *pgconn.PgError
			if !errors.As(err, &failure) || failure.Operation != tc.operation || failure.Category != tc.category || failure.Version != tc.version {
				t.Fatalf("unexpected failure classification: %v", err)
			}
            if strings.Contains(err.Error(),"private") || strings.Contains(err.Error(),"SELECT") || strings.Contains(err.Error(),"secret") {t.Fatalf("migration error string leaked: %s",err.Error())}
			if tc.phase != "schema" && (!errors.As(err, &pg) || SafeSQLState(err) != "08006") {
				t.Fatalf("lost SQLSTATE/cause: %v", err)
			}
			if tc.phase == "schema" && (errors.As(err, &pg) || SafeSQLState(err) != "unknown") {
				t.Fatalf("schema refusal misclassified: %v", err)
			}
			if !strings.Contains(diagnostics.Location(err), "apps/server/internal/platform/database/migrate.go:") {
				t.Fatalf("missing first database call site: %s", diagnostics.Location(err))
			}
			if tc.phase != "connect" && (!conn.closed || conn.rolledBack != tc.rollback) {
				t.Fatalf("lock session cleanup/transaction changed: %+v", conn)
			}
			if tc.phase == "commit" && failure.Category == "schema_refusal" {
				t.Fatal("uncertain commit treated as schema refusal")
			}
		})
	}
}
