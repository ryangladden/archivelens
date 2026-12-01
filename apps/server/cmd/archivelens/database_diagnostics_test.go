package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/database"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type failingReconcileStore struct {
	jobs.Store
	phase string
	err   error
}

func (s *failingReconcileStore) ExpireTimedOut(context.Context) ([]jobs.QueuedJob, error) {
	if s.phase == "expire" {
		return nil, s.err
	}
	return nil, nil
}
func (s *failingReconcileStore) PendingJobs(context.Context) ([]jobs.QueuedJob, error) {
	return nil, s.err
}

func TestDatabaseFailureEventsAreBoundedAtErrorAndDebug(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			cause := diagnostics.At(&pgconn.PgError{Code: "08006", Message: "postgres://private:secret@host SELECT secret_table"})
			for _, tc := range []struct {
				operation, category string
				version             int
			}{
				{"connect_migration_database", "database_unavailable", 0},
				{"lock_migration_database", "database_unavailable", 0},
				{"read_migration_history", "database_unavailable", 0},
				{"execute_migration", "migration_execution_failed", 41},
				{"commit_migration", "commit_uncertain", 41},
				{"verify_migration_history", "schema_refusal", 41},
			} {
				var logs bytes.Buffer
				logger := zerolog.New(&logs).Level(level)
				err := &database.MigrationFailure{Operation: tc.operation, Category: tc.category, Version: tc.version, Err: cause}
				if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "postgres://") {
					t.Fatalf("migration string leaked: %s", err)
				}
				migrationFailureEvent(logger.Error(), err).Msg("database initialization failed")
				entry := logs.String()
				for _, part := range []string{`"event":"operational_failure"`, `"operation":"` + tc.operation + `"`, `"db_category":"` + tc.category + `"`, `"sql_state":"08006"`, `"cause_origin":"apps/server/`} {
					if !strings.Contains(entry, part) {
						t.Fatalf("missing %s in %s", part, entry)
					}
				}
				if tc.version != 0 && !strings.Contains(entry, `"migration_version":41`) {
					t.Fatalf("missing version: %s", entry)
				}
				if strings.Count(entry, "\n") != 1 || strings.Contains(entry, "postgres://") || strings.Contains(entry, "SELECT") || strings.Contains(entry, "secret_table") {
					t.Fatalf("unsafe or duplicate event: %s", entry)
				}
			}
			for _, phase := range []string{"expire", "pending"} {
				var logs bytes.Buffer
				logger := zerolog.New(&logs).Level(level)
				var sentinel error = errors.New("private SQL and secret_table")
				expectedState := "unknown"
				if phase == "pending" {
					sentinel = &pgconn.PgError{Code: "08006", Message: "private SQL and secret_table"}
					expectedState = "08006"
				}
				store := &failingReconcileStore{phase: phase, err: sentinel}
				err := jobs.NewService(store, nil, nil).Reconcile(context.Background())
				if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret_table") {
					t.Fatalf("reconciliation string leaked: %s", err)
				}
				if !errors.Is(err, sentinel) {
					t.Fatalf("lost database cause: %v", err)
				}
				if phase == "pending" {
					var pg *pgconn.PgError
					if !errors.As(err, &pg) || pg.Code != "08006" {
						t.Fatalf("lost PostgreSQL cause: %v", err)
					}
				}
				logReconciliationFailure(logger, err)
				operation := "expire_timed_out_jobs"
				if phase == "pending" {
					operation = "load_pending_jobs"
				}
				entry := logs.String()
				if strings.Count(entry, "\n") != 1 || !strings.Contains(entry, `"operation":"`+operation+`"`) || !strings.Contains(entry, `"db_category":"database_unavailable"`) || !strings.Contains(entry, `"sql_state":"`+expectedState+`"`) || !strings.Contains(entry, `"cause_origin":"apps/server/internal/jobs/jobs.go:`) || strings.Contains(entry, "secret_table") || strings.Contains(entry, "private SQL") || strings.Contains(entry, "request_id") {
					t.Fatalf("unsafe reconciliation event: %s", entry)
				}
			}
		})
	}
}
