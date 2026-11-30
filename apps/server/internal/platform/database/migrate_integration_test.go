package database

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/migrations"
)

// ARCHIVELENS_MIGRATION_TEST_DATABASE_URL must point to a disposable, empty
// VectorChord PostgreSQL database. This test deliberately creates its schema.
func TestMigrateFreshIntegration(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_MIGRATION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires isolated VectorChord database")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer conn.Close(ctx)
	var count int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count); err != nil || count != 0 {
		t.Fatal("test database must have an empty public schema")
	}
	if err := Migrate(ctx, url); err != nil {
		t.Fatalf("fresh migration failed: %v", err)
	}
	if err := Migrate(ctx, url); err != nil {
		t.Fatalf("repeat migration failed: %v", err)
	}
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM public.archivelens_schema_migrations").Scan(&count); err != nil || count != 41 {
		t.Fatalf("unexpected applied migration count: %d, %v", count, err)
	}
	if _, err := conn.Exec(ctx, "UPDATE public.archivelens_schema_migrations SET checksum = 'invalid' WHERE version = 41"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, url); err == nil || !strings.Contains(err.Error(), "history mismatch") {
		t.Fatalf("tampered history accepted: %v", err)
	}
}

// Run alone against a different empty disposable database than the fresh test.
func TestMigrateConcurrentIntegration(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_MIGRATION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires isolated VectorChord database")
	}
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errors <- Migrate(context.Background(), url) }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatalf("concurrent migration failed: %v", err)
		}
	}
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer conn.Close(context.Background())
	var count int
	if err := conn.QueryRow(context.Background(), "SELECT count(*) FROM public.archivelens_schema_migrations").Scan(&count); err != nil || count != 41 {
		t.Fatalf("unexpected migration count: %d, %v", count, err)
	}
}

// Run alone against a different disposable empty database. Untracked schemas
// must never be adopted merely because a history table exists with zero rows.
func TestMigrateUntrackedSchemaIntegration(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_MIGRATION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires isolated VectorChord database")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE TABLE public.existing_user_data (id integer)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, url); err == nil || !strings.Contains(err.Error(), "untracked database") {
		t.Fatalf("accepted untracked schema: %v", err)
	}
	if _, err := conn.Exec(ctx, historyDDL); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, url); err == nil || !strings.Contains(err.Error(), "empty migration history with existing tables") {
		t.Fatalf("accepted partial history: %v", err)
	}
}

// Run only after the v0.0.2 init image successfully bootstraps this isolated DB.
func TestMigrateBootstrapMarkerIntegration(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_MIGRATION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires isolated v0.0.2 bootstrap database")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer conn.Close(ctx)
	var version int
	if err := conn.QueryRow(ctx, "SELECT migration_version FROM public.archivelens_release_bootstrap").Scan(&version); err != nil || version != 41 {
		t.Fatal("test requires v0.0.2 bootstrap marker")
	}
	if err := Migrate(ctx, url); err != nil {
		t.Fatalf("baseline migration failed: %v", err)
	}
	if err := Migrate(ctx, url); err != nil {
		t.Fatalf("repeated baseline failed: %v", err)
	}
	var count int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM public.archivelens_schema_migrations").Scan(&count); err != nil || count != 41 {
		t.Fatalf("unexpected baseline count: %d, %v", count, err)
	}
	files, err := migrations.All()
	if err != nil {
		t.Fatal(err)
	}
	broken := append(files, migrations.Migration{Version: 42, Name: "000042_test.up.sql", SQL: "CREATE TABLE upgrade_probe (id int); SELECT 1 / 0", Checksum: "broken"})
	if err := migrate(ctx, url, broken); err == nil {
		t.Fatal("failed upgrade accepted")
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('public.upgrade_probe') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("failed upgrade left partial table: %v, %v", exists, err)
	}
	working := append(files, migrations.Migration{Version: 42, Name: "000042_test.up.sql", SQL: "CREATE TABLE upgrade_probe (id int)", Checksum: "working"})
	if err := migrate(ctx, url, working); err != nil {
		t.Fatalf("upgrade after transactional failure failed: %v", err)
	}
	if err := migrate(ctx, url, working); err != nil {
		t.Fatalf("repeat upgrade failed: %v", err)
	}
	if err := Migrate(ctx, url); err == nil || !strings.Contains(err.Error(), "history mismatch") {
		t.Fatalf("older image accepted newer schema: %v", err)
	}
}
