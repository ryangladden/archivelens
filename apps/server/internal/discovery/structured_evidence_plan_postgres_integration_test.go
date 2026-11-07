package discovery

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Profile the three actual permission-scoped evidence queries and their
// repeated recheck, at two TEMP-table sizes with 200 authorized documents,
// two permitted associations and two directed edges per document. This is
// diagnostic only, not representative archive latency or an HTTP grant.
func TestStructuredEvidenceIndexedPlansAndRecheckAtTwoSyntheticSizes(t *testing.T) {
	if os.Getenv("ARCHIVELENS_TEST_QUERY_PLAN") != "1" {
		t.Skip("indexed synthetic evidence probe is opt-in")
	}
	tracer := &candidatePlanTracer{}
	ctx, db := candidateTestDBWithTracer(t, tracer)
	user, other, self, author, mention := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, sql := range []string{
		`ALTER TABLE documents ADD COLUMN title text NOT NULL DEFAULT ''`,
		`CREATE TEMP TABLE plan_evidence_rows (number integer PRIMARY KEY,document_id uuid,owner_id uuid)`,
		`CREATE UNIQUE INDEX ON document_permissions(user_id,document_id)`,
		`CREATE INDEX ON persons_documents(document_id,role,person_id)`,
		`CREATE INDEX ON person_permissions(user_id,person_id)`,
		`CREATE INDEX ON person_person_relationships(from_person_id,to_person_id)`,
		`CREATE INDEX ON documents(updated_at DESC,id DESC)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Self',''),($2,'Author',''),($3,'Mention','')`, []any{self, author, mention}},
		{`INSERT INTO person_permissions VALUES ($1,$4),($2,$4),($3,$4)`, []any{self, author, mention, user}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'wife'),($2,$3,'sister')`, []any{self, author, mention}},
		{`INSERT INTO plan_evidence_rows SELECT n,gen_random_uuid(),CASE WHEN n<=200 THEN $1::uuid ELSE $2::uuid END FROM generate_series(1,230) AS n`, []any{user, other}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		`INSERT INTO documents (id,title,document_type,upload_state,medium,updated_at)
          SELECT document_id,'Synthetic','letter','uploaded','visual','2026-01-01'::timestamptz+number*interval '1 minute' FROM plan_evidence_rows`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM plan_evidence_rows`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO persons_documents SELECT document_id,$1::uuid,'author'::person_document_role FROM plan_evidence_rows WHERE number<=200`, author); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO persons_documents SELECT document_id,$1::uuid,'mention'::person_document_role FROM plan_evidence_rows WHERE number<=200`, mention); err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	rows, err := db.Query(ctx, `SELECT document_id FROM plan_evidence_rows WHERE number<=200 ORDER BY number`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if len(ids) != MaxStructuredDocuments {
		t.Fatal("evidence probe must be bounded")
	}
	store := PostgresStructuredEvidence{DB: db}
	probe := func(size int) []StructuredEvidence {
		t.Helper()
		for _, sql := range []string{`ANALYZE documents`, `ANALYZE document_permissions`, `ANALYZE persons_documents`, `ANALYZE person_permissions`, `ANALYZE person_person_relationships`} {
			if _, err := db.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
		tracer.reads = nil
		evidence, err := store.LoadStructuredEvidence(ctx, user, ids)
		if err != nil || len(evidence) != MaxStructuredDocuments {
			t.Fatalf("bounded evidence read at size %d: %d %v", size, len(evidence), err)
		}
		for _, doc := range evidence {
			if len(doc.People) != 2 || len(doc.Edges) != 2 || doc.PeopleLimited || doc.EdgesLimited {
				t.Fatal("permitted roles/edges were truncated or invented", doc.DocumentID)
			}
		}
		if err := store.RevalidateStructuredEvidence(ctx, user, evidence); err != nil {
			t.Fatal("unchanged two-session-style recheck failed", err)
		}
		reads := append([]candidateTracedRead(nil), tracer.reads...)
		metadata, associations, edges := 0, 0, 0
		for _, read := range reads {
			kind, expected := "", 0
			switch {
			case strings.HasPrefix(read.sql, `SELECT d.id,d.title`):
				kind, expected = "metadata", MaxStructuredDocuments
			case strings.Contains(read.sql, `visible_edges AS (`):
				kind, expected = "edges", 2*MaxStructuredDocuments
			case strings.Contains(read.sql, `AS name`):
				kind, expected = "associations", 2*MaxStructuredDocuments
			default:
				continue
			}
			var raw []byte
			if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+read.sql, read.args...).Scan(&raw); err != nil {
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
			if err := json.Unmarshal(raw, &plan); err != nil || len(plan) != 1 || int(plan[0].Plan.ActualRows) != expected {
				t.Fatalf("unexpected %s evidence plan at %d documents: %+v %v", kind, size, plan, err)
			}
			t.Logf("synthetic indexed %s evidence/recheck: %d documents, %d rows, %.1f ms, local hits %d, local reads %d; not production latency", kind, size, expected, plan[0].ExecutionTime, plan[0].Plan.LocalHitBlocks, plan[0].Plan.LocalReadBlocks)
			switch kind {
			case "metadata":
				metadata++
			case "associations":
				associations++
			case "edges":
				edges++
			}
		}
		if metadata != 2 || associations != 2 || edges != 2 {
			t.Fatalf("not all initial and recheck SQL plans captured at %d: %d/%d/%d", size, metadata, associations, edges)
		}
		return evidence
	}
	probe(230)
	if _, err := db.Exec(ctx, `INSERT INTO plan_evidence_rows SELECT n,gen_random_uuid(),$1::uuid FROM generate_series(231,2230) AS n`, user); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO documents (id,title,document_type,upload_state,medium,updated_at)
           SELECT document_id,'Older','journal','uploaded','visual','2025-01-01'::timestamptz+number*interval '1 second' FROM plan_evidence_rows WHERE number>230`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM plan_evidence_rows WHERE number>230`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := probe(2230)
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1 AND document_id=$2`, user, ids[0]); err != nil {
		t.Fatal(err)
	}
	evidence, err := store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil || len(evidence) != MaxStructuredDocuments-1 {
		t.Fatal("revoked document reappeared after indexed probe", err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, snapshot); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("recheck accepted a revoked document", err)
	}
}
