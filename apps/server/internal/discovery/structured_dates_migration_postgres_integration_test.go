package discovery

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Apply the actual ordered 000033 SQL to an isolated pre-migration temp
// documents table. Unlike a hand-built precision column, this checks the
// legacy Jan 1 backfill and the enforced year-only write contract.
func TestStructuredDatePrecisionAgainstAppliedMigration(t *testing.T) {
	ctx, db := candidateTestDB(t)
	if _, err := db.Exec(ctx, `ALTER TABLE documents DROP COLUMN document_date_precision`); err != nil {
		t.Fatal(err)
	}
	user, legacyJan, legacyLate, year1969, year1970, missing := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO documents (id,document_type,upload_state,medium,updated_at,document_date) VALUES
        ($1,'letter','uploaded','visual','2026-01-01','1969-01-01'),
        ($2,'letter','uploaded','visual','2026-01-02','1969-12-31'),
        ($3,'letter','uploaded','visual','2026-01-03',NULL)`, legacyJan, legacyLate, missing); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../migrations/000033_document_date_precision.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(script)); err != nil {
		t.Fatal(err)
	}
	var backfill string
	if err := db.QueryRow(ctx, `SELECT document_date_precision FROM documents WHERE id=$1`, legacyJan).Scan(&backfill); err != nil || backfill != "day" {
		t.Fatalf("legacy January 1 silently became a whole year: %s %v", backfill, err)
	}
	var missingPrecision *string
	if err := db.QueryRow(ctx, `SELECT document_date_precision FROM documents WHERE id=$1`, missing).Scan(&missingPrecision); err != nil || missingPrecision != nil {
		t.Fatalf("undated legacy record gained precision: %v %v", missingPrecision, err)
	}
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents (id,document_type,upload_state,medium,updated_at,document_date,document_date_precision) VALUES ($1,'journal','uploaded','visual','2026-01-04','1969-01-01','year')`, []any{year1969}},
		{`INSERT INTO documents (id,document_type,upload_state,medium,updated_at,document_date,document_date_precision) VALUES ($1,'letter','uploaded','visual','2026-01-05','1970-01-01','year')`, []any{year1970}},
		{`INSERT INTO document_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$2)`, []any{legacyJan, user, legacyLate, year1969, year1970, missing}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(ctx, `UPDATE documents SET document_date_precision='year' WHERE id=$1`, legacyLate)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatal("non-January-1 year edit bypassed migration constraint", err)
	}
	_, err = db.Exec(ctx, `UPDATE documents SET document_date_precision='year' WHERE id=$1`, missing)
	var constraintErr *pgconn.PgError
	if !errors.As(err, &constraintErr) || constraintErr.Code != "23514" {
		t.Fatal("missing stored date accepted a year precision", err)
	}
	boundary := "1969-06-01"
	got, err := (PostgresStructuredCandidates{DB: db}).FindStructuredCandidates(ctx, user, StructuredCandidateQuery{
		DocumentTypes: []string{"letter", "journal"}, Date: &DateIntent{Before: &boundary, Hard: true}})
	if err != nil || len(got.Items) != 1 || got.Items[0] != legacyJan {
		t.Fatalf("year-only date partially overlapped hard bound or legacy Jan 1 became a year: %+v %v", got, err)
	}
	date := time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
	dayMatch, err := EvaluateStoredDateWithPrecision(&DateIntent{Before: &boundary}, &date, "day")
	if err != nil || dayMatch.Status != "verified" {
		t.Fatal("backfilled January 1 day did not prove its date", dayMatch, err)
	}
	yearMatch, err := EvaluateStoredDateWithPrecision(&DateIntent{Before: &boundary}, &date, "year")
	if err != nil || yearMatch.Status != "unknown" {
		t.Fatal("overlapping explicit year became an invented day", yearMatch, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1 AND document_id=$2`, user, legacyJan); err != nil {
		t.Fatal(err)
	}
	got, err = (PostgresStructuredCandidates{DB: db}).FindStructuredCandidates(ctx, user, StructuredCandidateQuery{
		DocumentTypes: []string{"letter", "journal"}, Date: &DateIntent{Before: &boundary, Hard: true}})
	if err != nil || len(got.Items) != 0 {
		t.Fatal("revoked legacy document survived hard-bound query", got, err)
	}
}
