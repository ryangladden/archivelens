package discovery

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type candidatePlanTracer struct {
	sql   string
	args  []any
	reads []candidateTracedRead
}
type candidateTracedRead struct {
	sql  string
	args []any
}

func (p *candidatePlanTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	p.sql, p.args = data.SQL, append([]any(nil), data.Args...)
	if strings.HasPrefix(data.SQL, "SELECT ") || strings.HasPrefix(data.SQL, "WITH ") {
		p.reads = append(p.reads, candidateTracedRead{data.SQL, append([]any(nil), data.Args...)})
	}
	return ctx
}
func (*candidatePlanTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// The traced SQL/arguments come from the production metadata candidate
// reader, not a copied query. Fixture data is synthetic and TEMPORARY. No
// measured latency here establishes an archive or release performance bound.
func TestMetadataCandidateIndexedPlanAtTwoSyntheticSizes(t *testing.T) {
	if os.Getenv("ARCHIVELENS_TEST_QUERY_PLAN") != "1" {
		t.Skip("indexed synthetic query-plan probe is opt-in")
	}
	tracer := &candidatePlanTracer{}
	ctx, db := candidateTestDBWithTracer(t, tracer)
	user, other, author := uuid.New(), uuid.New(), uuid.New()
	for _, sql := range []string{
		`CREATE TEMP TABLE plan_rows (number integer PRIMARY KEY,document_id uuid,owner_id uuid,document_type text)`,
		`CREATE UNIQUE INDEX ON document_permissions(user_id,document_id)`,
		`CREATE INDEX ON documents(updated_at DESC,id DESC)`,
		`CREATE INDEX ON person_permissions(user_id,person_id)`,
		`CREATE INDEX ON persons_documents(document_id,role,person_id)`,
		`CREATE INDEX ON person_aliases(user_id,person_id,alias)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO persons VALUES ($1,'Writer','')`, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, author, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO plan_rows
        SELECT n,gen_random_uuid(),CASE WHEN n<=235 THEN $1::uuid ELSE $2::uuid END,
          CASE WHEN n%2=0 THEN 'letter' ELSE 'journal' END
        FROM generate_series(1,265) AS n`, user, other); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO documents (id,document_type,upload_state,medium,updated_at)
          SELECT document_id,document_type,'uploaded','visual','2026-01-01'::timestamptz+number*interval '1 minute' FROM plan_rows`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM plan_rows`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO persons_documents SELECT document_id,$1::uuid,'author'::person_document_role FROM plan_rows WHERE number<=205`, author); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`ANALYZE documents`, `ANALYZE document_permissions`, `ANALYZE persons_documents`, `ANALYZE person_permissions`} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	q := StructuredCandidateQuery{AuthorID: author, AuthorName: "Writer", DocumentTypes: []string{"letter", "journal"}}
	probe := func(size, expectedRows int) {
		t.Helper()
		selected, err := (PostgresStructuredCandidates{DB: db}).FindStructuredCandidates(ctx, user, q)
		if err != nil || len(selected.Items) != MaxStructuredDocuments || !selected.CandidateLimited {
			t.Fatalf("bounded preferred/general metadata sources failed at size %d: %+v %v", size, selected, err)
		}
		sql, args := tracer.sql, append([]any(nil), tracer.args...)
		for _, id := range selected.Items {
			var n int
			if err := db.QueryRow(ctx, `SELECT number FROM plan_rows WHERE document_id=$1`, id).Scan(&n); err != nil || n >= 236 && n <= 265 {
				t.Fatalf("hidden newer document consumed a source slot at size %d: %d %v", size, n, err)
			}
		}
		var raw []byte
		if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+sql, args...).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var plan []struct {
			Plan struct {
				ActualRows      float64 `json:"Actual Rows"`
				LocalHitBlocks  int64   `json:"Local Hit Blocks"`
				LocalReadBlocks int64   `json:"Local Read Blocks"`
			} `json:"Plan"`
			ExecutionTime float64 `json:"Execution Time"`
		}
		if err := json.Unmarshal(raw, &plan); err != nil || len(plan) != 1 || int(plan[0].Plan.ActualRows) != expectedRows {
			t.Fatalf("source limits not present in executed plan at size %d: %+v %v", size, plan, err)
		}
		t.Logf("synthetic indexed metadata preferred/general: %d documents, %d bounded source rows, %.1f ms, local hits %d, local reads %d; not production latency", size, expectedRows, plan[0].ExecutionTime, plan[0].Plan.LocalHitBlocks, plan[0].Plan.LocalReadBlocks)
	}
	probe(265, 231) // 205 preferred, 30 authorized general; 30 newer hidden
	if _, err := db.Exec(ctx, `INSERT INTO plan_rows SELECT n,gen_random_uuid(),$1::uuid,
        CASE WHEN n%2=0 THEN 'letter' ELSE 'journal' END FROM generate_series(266,2265) AS n`, user); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO documents (id,document_type,upload_state,medium,updated_at)
          SELECT document_id,document_type,'uploaded','visual','2025-01-01'::timestamptz+number*interval '1 second' FROM plan_rows WHERE number>265`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM plan_rows WHERE number>265`,
		`ANALYZE documents`, `ANALYZE document_permissions`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	probe(2265, 402) // both independent SQL sources hit their 201-row bound
}
