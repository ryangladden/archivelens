package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/ryangladden/archivelens/apps/server/migrations"
)

// Migrate applies supported versions under a session-level lock. It accepts
// fresh databases and v0.0.2's completed 000041 bootstrap marker; older
// untracked and partially initialized schemas require a reviewed baseline.
// Only --init-db and explicitly enabled auto-init invoke it; other startup
// paths do not apply migrations.
func Migrate(ctx context.Context, databaseURL string) error {
	files, err := migrations.All()
	if err != nil {
		return schemaRefusal("load_migration_bundle", 0, err)
	}
	return migrate(ctx, databaseURL, files)
}

// migrate accepts an injected bundle for isolated upgrade/failure tests. Only
// Migrate, which verifies the actual embedded bundle, is used by the CLI.
func migrate(ctx context.Context, databaseURL string, files []migrations.Migration) error {
	return migrateWithConnect(ctx, databaseURL, files, func(ctx context.Context, url string) (migrationConn, error) { return pgx.Connect(ctx, url) })
}

// The connector is injectable for failure tests; production uses a dedicated pgx session.
type migrationConn interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Begin(context.Context) (pgx.Tx, error)
	Close(context.Context) error
}

func migrateWithConnect(ctx context.Context, databaseURL string, files []migrations.Migration, connect func(context.Context, string) (migrationConn, error)) error {
	conn, err := connect(ctx, databaseURL)
	if err != nil {
		return databaseFailure("connect_migration_database", 0, err)
	}
	// A dedicated connection holds the lock for inspection, each migration and
	// its history insert. Bound cleanup even when the caller's context has been
	// cancelled; closing the connection releases any remaining session lock.
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = conn.Close(cleanupCtx)
	}()
	lockCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err = conn.Exec(lockCtx, "SELECT pg_advisory_lock(478290041)"); err != nil {
		return databaseFailure("lock_migration_database", 0, err)
	}

	var history, marker bool
	if err = conn.QueryRow(ctx, "SELECT to_regclass('public.archivelens_schema_migrations') IS NOT NULL, to_regclass('public.archivelens_release_bootstrap') IS NOT NULL").Scan(&history, &marker); err != nil {
		return databaseFailure("inspect_migration_state", 0, err)
	}
	if !history {
		if marker {
			var count, version int
			var documents, scores bool
			err = conn.QueryRow(ctx, `SELECT count(*), min(migration_version),
                to_regclass('public.documents') IS NOT NULL,
                EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public'
                    AND table_name = 'segment_classifications' AND column_name = 'secondary_scores')
                FROM public.archivelens_release_bootstrap`).Scan(&count, &version, &documents, &scores)
			if err != nil {
				return databaseFailure("inspect_bootstrap_marker", 0, err)
			}
			if count != 1 || version != 41 || !documents || !scores {
				return schemaRefusal("verify_bootstrap_schema", 0, fmt.Errorf("unrecognized bootstrap marker or schema; manual review required"))
			}
			if err = seedHistory(ctx, conn, files[:41]); err != nil {
				return err
			}
		} else {
			var count int
			if err = conn.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count); err != nil {
				return databaseFailure("inspect_migration_schema", 0, err)
			}
			if count != 0 {
				return schemaRefusal("verify_migration_schema", 0, fmt.Errorf("untracked database; manual baseline required"))
			}
			// The existing extension set is required by the SQL migrations. Keep
			// extension installation in the same session, before creating history.
			if _, err = conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector; CREATE EXTENSION IF NOT EXISTS vchord CASCADE", pgx.QueryExecModeSimpleProtocol); err != nil {
				return databaseFailure("setup_migration_extensions", 0, err)
			}
			if _, err = conn.Exec(ctx, historyDDL); err != nil {
				return databaseFailure("initialize_migration_history", 0, err)
			}
		}
	}
	rows, err := conn.Query(ctx, "SELECT version, name, checksum FROM public.archivelens_schema_migrations ORDER BY version")
	if err != nil {
		return databaseFailure("read_migration_history", 0, err)
	}
	applied := 0
	for rows.Next() {
		var version int
		var name, checksum string
		if err = rows.Scan(&version, &name, &checksum); err != nil {
			break
		}
		if version != applied+1 || version > len(files) || name != files[version-1].Name || checksum != files[version-1].Checksum {
			logVersion := 0
			if version > 0 && version <= len(files) {
				logVersion = version
			}
			err = schemaRefusal("verify_migration_history", logVersion, fmt.Errorf("migration history mismatch at version %d", version))
			break
		}
		applied++
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		var failure *MigrationFailure
		if errors.As(err, &failure) {
			return err
		}
		return databaseFailure("verify_migration_history", 0, err)
	}
	if applied == 0 {
		var otherTables int
		if err = conn.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'
            AND tablename <> 'archivelens_schema_migrations'`).Scan(&otherTables); err != nil {
			return databaseFailure("inspect_empty_history", 0, err)
		}
		if otherTables != 0 {
			return schemaRefusal("verify_empty_history", 0, fmt.Errorf("empty migration history with existing tables; manual review required"))
		}
	}
	for _, file := range files[applied:] {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return databaseFailure("begin_migration", file.Version, err)
		}
		if _, err = tx.Exec(ctx, file.SQL, pgx.QueryExecModeSimpleProtocol); err == nil {
			_, err = tx.Exec(ctx, "INSERT INTO public.archivelens_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", file.Version, file.Name, file.Checksum)
		}
		if err != nil {
			failure := migrationExecutionFailure(file.Version, err)
			_ = tx.Rollback(context.Background())
			return failure
		}
		if err = tx.Commit(ctx); err != nil {
			return uncertainCommit("commit_migration", file.Version, err)
		}
	}
	return nil
}

const historyDDL = `CREATE TABLE public.archivelens_schema_migrations (
 version integer PRIMARY KEY CHECK (version > 0),
 name text NOT NULL,
 checksum text NOT NULL,
 applied_at timestamptz NOT NULL DEFAULT now()
)`

func seedHistory(ctx context.Context, conn migrationConn, files []migrations.Migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return databaseFailure("begin_baseline", 0, err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, historyDDL); err != nil {
		return databaseFailure("initialize_baseline_history", 0, err)
	}
	for _, file := range files {
		if _, err = tx.Exec(ctx, "INSERT INTO public.archivelens_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", file.Version, file.Name, file.Checksum); err != nil {
			return databaseFailure("record_baseline_history", file.Version, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return uncertainCommit("commit_baseline", 0, err)
	}
	return nil
}
