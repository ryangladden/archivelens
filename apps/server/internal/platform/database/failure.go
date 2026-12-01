package database

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// MigrationFailure retains the underlying cause without exposing SQL, credentials,
// or dependency messages to the startup logger. Version is from the verified bundle.
type MigrationFailure struct {
	Operation, Category string
	Version             int
	Err                 error
}

func (f *MigrationFailure) Error() string {
	switch f.Category {
	case "schema_refusal":
		if f.Operation == "verify_migration_history" {
			return "migration history mismatch; manual review required"
		}
		if f.Operation == "verify_empty_history" {
			return "empty migration history with existing tables; manual review required"
		}
		return "migration schema refused; manual review required"
	case "commit_uncertain":
		return "migration commit uncertain; inspect database before retry"
	default:
		return "migration database operation failed"
	}
}
func (f *MigrationFailure) Unwrap() error { return f.Err }
func migrationFailure(operation, category string, version int, err error) error {
	return &MigrationFailure{Operation: operation, Category: category, Version: version, Err: diagnostics.AtWithSkip(err, 2)}
}
func schemaRefusal(operation string, version int, err error) error {
	return migrationFailure(operation, "schema_refusal", version, err)
}
func databaseFailure(operation string, version int, err error) error {
	return migrationFailure(operation, "database_unavailable", version, err)
}
func migrationExecutionFailure(version int, err error) error {
	return migrationFailure("execute_migration", "migration_execution_failed", version, err)
}
func uncertainCommit(operation string, version int, err error) error {
	return migrationFailure(operation, "commit_uncertain", version, err)
}

// Only known SQLSTATEs are allowed into logs; messages, query text and positions are not.
func SafeSQLState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "08001", "08003", "08006", "40P01", "55P03", "57014", "23505", "42P01", "42P08", "42501", "XX000":
			return pg.Code
		}
	}
	return "unknown"
}
