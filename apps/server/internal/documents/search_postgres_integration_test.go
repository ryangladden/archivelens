package documents

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Temporary tables shadow the real schema: permissions and revision selection
// are exercised by the production search SQL without modifying user data.
func TestSearchPermissionAndLatestReviewedTextWithPostgres(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, statement := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY, title text, created_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE document_permissions (document_id uuid, user_id uuid)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY, document_id uuid, status text, updated_at timestamptz)`,
		`CREATE TEMP TABLE document_spans (id uuid PRIMARY KEY, ordinal int)`,
		`CREATE TEMP TABLE span_normalizations (normalization_version_id uuid, span_id uuid, normalized_content text, reviewed_content text)`,
		`CREATE TEMP TABLE page_spans (span_id uuid, page_id uuid)`,
		`CREATE TEMP TABLE pages (id uuid, page_number int)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	user, otherUser := uuid.New(), uuid.New()
	accessible, hidden := uuid.New(), uuid.New()
	oldVersion, newVersion, hiddenVersion := uuid.New(), uuid.New(), uuid.New()
	oldSpan, currentSpan, hiddenSpan := uuid.New(), uuid.New(), uuid.New()
	for _, doc := range []uuid.UUID{accessible, hidden} {
		if _, err := pool.Exec(ctx, `INSERT INTO documents (id,title) VALUES ($1,'test document')`, doc); err != nil {
			t.Fatal(err)
		}
	}
	for _, permission := range [][2]uuid.UUID{{accessible, user}, {hidden, otherUser}} {
		if _, err := pool.Exec(ctx, `INSERT INTO document_permissions (document_id,user_id) VALUES ($1,$2)`, permission[0], permission[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []struct {
		id, document uuid.UUID
		updated      string
	}{
		{oldVersion, accessible, "2020-01-01"}, {newVersion, accessible, "2021-01-01"}, {hiddenVersion, hidden, "2021-01-01"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO normalization_versions (id,document_id,status,updated_at) VALUES ($1,$2,'succeeded',$3::timestamptz)`, version.id, version.document, version.updated); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		span, version      uuid.UUID
		original, reviewed string
	}{
		{oldSpan, oldVersion, "needle in superseded version", ""},
		{currentSpan, newVersion, "unreviewed draft", "needle in reviewed content"},
		{hiddenSpan, hiddenVersion, "needle in secret content", ""},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO document_spans (id,ordinal) VALUES ($1,0)`, row.span); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO span_normalizations (normalization_version_id,span_id,normalized_content,reviewed_content) VALUES ($1,$2,$3,NULLIF($4,''))`, row.version, row.span, row.original, row.reviewed); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	results, total, err := store.Search(ctx, user, "needle", true, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(results) != 1 || results[0].DocumentID != accessible || results[0].SpanID != currentSpan || results[0].MatchType != "exact" {
		t.Fatalf("unexpected authorized results: total=%d results=%+v", total, results)
	}
	if results[0].Snippet != "needle in reviewed content" {
		t.Fatalf("search returned unreviewed text: %q", results[0].Snippet)
	}
	results, total, err = store.Search(ctx, user, "needel", true, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(results) != 1 || results[0].DocumentID != accessible || results[0].MatchType != "fuzzy" {
		t.Fatalf("unexpected fuzzy results: total=%d results=%+v", total, results)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, accessible, user); err != nil {
		t.Fatal(err)
	}
	results, total, err = store.Search(ctx, user, "needle", true, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 || len(results) != 0 {
		t.Fatalf("revoked access returned %d results", total)
	}
}
