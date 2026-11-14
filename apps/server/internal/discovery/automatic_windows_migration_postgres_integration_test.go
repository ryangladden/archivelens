package discovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Apply the REAL ordered migration in an isolated schema. Do not migrate the
// existing development database as an incidental effect of a test.
func discoveryWindowTestDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	return discoveryWindowTestDBAtVersion(t, true)
}

func discoveryWindowTestDBAtVersion(t *testing.T, withClassifiedRefs bool) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	t.Cleanup(cancel)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "discovery_window_test_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	if _, err = admin.Exec(ctx, fmt.Sprintf(`CREATE SCHEMA %s`, schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, fmt.Sprintf(`DROP SCHEMA %s CASCADE`, schema))
	})
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.MaxConns = 4
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err = db.Exec(ctx, `CREATE TABLE users (id uuid PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../migrations/000034_discovery_result_windows.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	if withClassifiedRefs {
		classifiedMigration, readErr := os.ReadFile("../../migrations/000035_discovery_classified_window_refs.up.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(classifiedMigration)); err != nil {
			t.Fatal(err)
		}
		witnessMigration, readErr := os.ReadFile("../../migrations/000036_discovery_classified_excerpt_witness.up.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(witnessMigration)); err != nil {
			t.Fatal(err)
		}
		rankMigration, readErr := os.ReadFile("../../migrations/000037_discovery_classified_rank_witness.up.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(rankMigration)); err != nil {
			t.Fatal(err)
		}
		mappingMigration, readErr := os.ReadFile("../../migrations/000038_discovery_taxonomy_mapping_seal.up.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(ctx, string(mappingMigration)); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, db
}

func TestDiscoveryWindowMigrationBoundsReferencesAndCascadesOwner(t *testing.T) {
	ctx, db := discoveryWindowTestDBAtVersion(t, false)
	user, window, doc := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	fingerprint := make([]byte, 32)
	_, err := db.Exec(ctx, `INSERT INTO discovery_result_windows
 (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,page_size,item_count,structured_status,semantic_status,candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,expires_at)
 VALUES ($1,$2,$3,$6,$4,$5,20,1,'ok','not_requested',false,false,false,false,now()+interval '15 minutes')`, window, user, fingerprint, ScoreVersion, AutomaticOrderVersion, make([]byte, 32))
	if err != nil {
		t.Fatal("valid short-lived window rejected", err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO discovery_result_window_items VALUES ($1,0,$2,now(),decode(repeat('aa',32),'hex'),NULL,'metadata_only')`, window, doc); err != nil {
		t.Fatal(err)
	}
	tokenHash := make([]byte, 32)
	if _, err = db.Exec(ctx, `INSERT INTO discovery_result_window_cursors VALUES ($1,$2,0)`, tokenHash, window); err != nil {
		t.Fatal(err)
	}
	invalid := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO discovery_result_window_items VALUES ($1,1,$2,now(),decode(repeat('aa',32),'hex'),NULL,'metadata_only')`, []any{window, doc}},
		{`INSERT INTO discovery_result_window_items VALUES ($1,1,$2,now(),decode(repeat('aa',32),'hex'),NULL,'checked_ann')`, []any{window, uuid.New()}},
		{`INSERT INTO discovery_result_window_items VALUES ($1,1,$2,now(),decode('aa','hex'),NULL,'metadata_only')`, []any{window, uuid.New()}},
		{`INSERT INTO discovery_result_window_cursors VALUES ($1,$2,201)`, []any{append([]byte{1}, make([]byte, 31)...), window}},
		{`UPDATE discovery_result_windows SET expires_at=created_at+interval '16 minutes' WHERE id=$1`, []any{window}},
		{`UPDATE discovery_result_windows SET item_count=201 WHERE id=$1`, []any{window}},
		{`UPDATE discovery_result_windows SET semantic_status='ok' WHERE id=$1`, []any{window}},
	}
	for _, test := range invalid {
		_, err = db.Exec(ctx, test.sql, test.args...)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || (pg.Code != "23505" && pg.Code != "23514") {
			t.Fatal("migration accepted unbounded or inconsistent window data", test.sql, err)
		}
	}
	if _, err = db.Exec(ctx, `DELETE FROM users WHERE id=$1`, user); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"discovery_result_windows", "discovery_result_window_items", "discovery_result_window_cursors"} {
		var count int
		if err = db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatal("account deletion left sensitive window references", table, count, err)
		}
	}
}
