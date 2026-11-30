package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/migrations"
)

// Migrate applies supported versions under a session-level lock. It accepts
// fresh databases and v0.0.2's completed 000041 bootstrap marker; older
// untracked and partially initialized schemas require a reviewed baseline.
// This is not yet wired to Compose or server startup.
func Migrate(ctx context.Context, databaseURL string) error {
	files, err := migrations.All()
	if err != nil {
		return fmt.Errorf("migration bundle invalid: %w", err)
	}
	return migrate(ctx, databaseURL, files)
}

// migrate accepts an injected bundle for isolated upgrade/failure tests. Only
// Migrate, which verifies the actual embedded bundle, is used by the CLI.
func migrate(ctx context.Context, databaseURL string, files []migrations.Migration) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("migration database connection failed: %w", err)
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
		return fmt.Errorf("migration lock failed: %w", err)
	}

	var history, marker bool
	if err = conn.QueryRow(ctx, "SELECT to_regclass('public.archivelens_schema_migrations') IS NOT NULL, to_regclass('public.archivelens_release_bootstrap') IS NOT NULL").Scan(&history, &marker); err != nil {
		return fmt.Errorf("migration state inspection failed: %w", err)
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
			if err != nil || count != 1 || version != 41 || !documents || !scores {
				return fmt.Errorf("unrecognized bootstrap marker or schema; manual review required")
			}
			if err = seedHistory(ctx, conn, files[:41]); err != nil {
				return err
			}
		} else {
			var count int
			if err = conn.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count); err != nil {
				return fmt.Errorf("migration schema inspection failed: %w", err)
			}
			if count != 0 {
				return fmt.Errorf("untracked database; manual baseline required")
			}
			// The existing extension set is required by the SQL migrations. Keep
			// extension installation in the same session, before creating history.
			if _, err = conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector; CREATE EXTENSION IF NOT EXISTS vchord CASCADE", pgx.QueryExecModeSimpleProtocol); err != nil {
				return fmt.Errorf("migration extension setup failed: %w", err)
			}
			if _, err = conn.Exec(ctx, historyDDL); err != nil {
				return fmt.Errorf("migration history initialization failed: %w", err)
			}
		}
	}
	rows, err := conn.Query(ctx, "SELECT version, name, checksum FROM public.archivelens_schema_migrations ORDER BY version")
	if err != nil {
		return fmt.Errorf("migration history read failed: %w", err)
	}
	applied := 0
	for rows.Next() {
		var version int
		var name, checksum string
		if err = rows.Scan(&version, &name, &checksum); err != nil {
			break
		}
		if version != applied+1 || version > len(files) || name != files[version-1].Name || checksum != files[version-1].Checksum {
			err = fmt.Errorf("migration history mismatch at version %d", version)
			break
		}
		applied++
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return fmt.Errorf("migration history verification failed: %w", err)
	}
	if applied == 0 {
		var otherTables int
		if err = conn.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'
            AND tablename <> 'archivelens_schema_migrations'`).Scan(&otherTables); err != nil {
			return fmt.Errorf("migration empty-history inspection failed: %w", err)
		}
		if otherTables != 0 {
			return fmt.Errorf("empty migration history with existing tables; manual review required")
		}
	}
	for _, file := range files[applied:] {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("migration %06d transaction failed: %w", file.Version, err)
		}
		if _, err = tx.Exec(ctx, file.SQL, pgx.QueryExecModeSimpleProtocol); err == nil {
			_, err = tx.Exec(ctx, "INSERT INTO public.archivelens_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", file.Version, file.Name, file.Checksum)
		}
		if err != nil {
			_ = tx.Rollback(context.Background())
			return fmt.Errorf("migration %06d failed: %w", file.Version, err)
		}
		if err = tx.Commit(ctx); err != nil {
			return fmt.Errorf("migration %06d commit uncertain; inspect database before retry: %w", file.Version, err)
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

func seedHistory(ctx context.Context, conn *pgx.Conn, files []migrations.Migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migration baseline transaction failed: %w", err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, historyDDL); err != nil {
		return fmt.Errorf("migration baseline history failed: %w", err)
	}
	for _, file := range files {
		if _, err = tx.Exec(ctx, "INSERT INTO public.archivelens_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", file.Version, file.Name, file.Checksum); err != nil {
			return fmt.Errorf("migration baseline %06d failed: %w", file.Version, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("migration baseline commit uncertain: %w", err)
	}
	return nil
}
