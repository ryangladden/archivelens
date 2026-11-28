package discovery

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIndependentClassificationCandidatesAuthorizeAndValidateBeforeLimit(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	tracer := &candidatePlanTracer{}
	if os.Getenv("ARCHIVELENS_TEST_QUERY_PLAN") == "1" {
		cfg.ConnConfig.Tracer = tracer
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, sql := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,upload_state text,medium text,updated_at timestamptz,document_date date,document_date_precision text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text,taxonomy_manifest jsonb)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text)`,
		`CREATE TEMP TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
		`CREATE TEMP TABLE test_rows (number integer PRIMARY KEY,document_id uuid,trans_id uuid,norm_id uuid,seg_run_id uuid,class_id uuid,seg_id uuid,owner_id uuid)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	_, err = db.Exec(ctx, `INSERT INTO test_rows
      SELECT number,gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),
        CASE WHEN number<=205 THEN $1::uuid ELSE $2::uuid END
      FROM generate_series(1,235) AS number`, user, other)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO documents SELECT document_id,'uploaded','visual','2026-01-01'::timestamptz+number*interval '1 minute',CASE WHEN number=202 THEN '1969-01-01'::date WHEN number<202 THEN '1965-04-12'::date ELSE '1975-04-12'::date END,CASE WHEN number=202 THEN 'year' ELSE 'day' END FROM test_rows`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM test_rows`,
		`INSERT INTO transcription_versions SELECT trans_id,document_id,'succeeded','2026-01-01' FROM test_rows`,
		`INSERT INTO normalization_versions SELECT norm_id,document_id,trans_id,'succeeded','2026-01-01' FROM test_rows`,
		`INSERT INTO segmentation_runs SELECT seg_run_id,document_id,norm_id,'succeeded','2026-01-01',1 FROM test_rows`,
		`INSERT INTO classification_runs SELECT class_id,document_id,seg_run_id,'succeeded','2026-01-01',1,'emotions-v2','themes-v2',
          '{"version":0,"hash":"legacy","emotions":{"joy":"legacy"},"themes":{},"complete":{"emotions":{"joy":"legacy"},"themes":{}}}'::jsonb FROM test_rows`,
		`INSERT INTO document_segments SELECT seg_id,seg_run_id,'matched passage' FROM test_rows`,
		`INSERT INTO segment_classifications SELECT class_id,seg_id,encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb FROM test_rows`,
		`UPDATE segment_classifications sc SET content_sha256=repeat('0',64) FROM test_rows f WHERE f.number=205 AND sc.segment_id=f.seg_id`,
		`UPDATE classification_runs c SET theme_taxonomy_version='themes-v1' FROM test_rows f WHERE f.number=204 AND c.id=f.class_id`,
		`DELETE FROM segment_classifications sc USING test_rows f WHERE f.number=203 AND sc.segment_id=f.seg_id`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var expected uuid.UUID
	if err := db.QueryRow(ctx, `SELECT document_id FROM test_rows WHERE number=202`).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	store := PostgresClassifiedEvidence{DB: db}
	q := ClassificationCandidateQuery{Emotions: []string{"joy"}}
	result, err := store.FindClassificationCandidates(ctx, user, q)
	if err != nil || len(result.Items) != MaxStructuredDocuments || !result.CandidateLimited || result.Items[0] != expected {
		t.Fatalf("authorized current taxonomy candidates not independently bounded: %v size=%d", err, len(result.Items))
	}
	for _, id := range result.Items {
		var number int
		if err := db.QueryRow(ctx, `SELECT number FROM test_rows WHERE document_id=$1`, id).Scan(&number); err != nil {
			t.Fatal(err)
		}
		if number > 202 {
			t.Fatalf("hidden/stale/incomplete candidate %d consumed a source slot", number)
		}
	}
	boundary := "1970"
	withHard, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: []string{"joy"}, Date: &DateIntent{Before: &boundary, Hard: true}})
	if err != nil || len(withHard.Items) != MaxStructuredDocuments || withHard.Items[0] != expected || !withHard.CandidateLimited {
		t.Fatalf("hard taxonomy date applied after source limit: %v %+v", err, withHard)
	}
	earlier := "1969"
	older, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: []string{"joy"}, Date: &DateIntent{Before: &earlier, Hard: true}})
	if err != nil || len(older.Items) != MaxStructuredDocuments || older.Items[0] == expected {
		t.Fatalf("year precision escaped hard taxonomy bound: %v %+v", err, older)
	}
	noMatches, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: []string{"joy"}, Date: &DateIntent{After: &boundary, Hard: true}})
	if err != nil || len(noMatches.Items) != 0 {
		t.Fatalf("hard year exclusion failed: %v %+v", err, noMatches)
	}
	otherResult, err := store.FindClassificationCandidates(ctx, other, q)
	if err != nil || len(otherResult.Items) != 30 || otherResult.CandidateLimited {
		t.Fatalf("other user's independent candidates leaked: %v size=%d", err, len(otherResult.Items))
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions p USING test_rows f WHERE f.number=202 AND p.document_id=f.document_id AND p.user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	result, err = store.FindClassificationCandidates(ctx, user, q)
	if err != nil || len(result.Items) != MaxStructuredDocuments || result.Items[0] == expected {
		t.Fatalf("revoked candidate still visible: %v", err)
	}
	if os.Getenv("ARCHIVELENS_TEST_QUERY_PLAN") == "1" {
		profileIndependentClassificationPlan(t, ctx, db, user, tracer)
	}
}

// A reproducible, opt-in synthetic profile. This is a plan/regression probe,
// NOT a representative production latency or model-accuracy measurement.
func profileIndependentClassificationPlan(t *testing.T, ctx context.Context, db *pgxpool.Pool, user uuid.UUID, tracer *candidatePlanTracer) {
	t.Helper()
	for _, sql := range []string{
		`CREATE UNIQUE INDEX ON document_permissions(user_id,document_id)`,
		`CREATE INDEX ON transcription_versions(document_id,updated_at DESC,id DESC)`,
		`CREATE INDEX ON normalization_versions(document_id,transcription_version_id,updated_at DESC,id DESC)`,
		`CREATE INDEX ON segmentation_runs(document_id,normalization_version_id,updated_at DESC,id DESC)`,
		`CREATE INDEX ON classification_runs(document_id,segmentation_run_id,updated_at DESC,id DESC)`,
		`CREATE INDEX ON document_segments(segmentation_run_id)`,
		`CREATE UNIQUE INDEX ON segment_classifications(classification_run_id,segment_id)`,
		`ANALYZE documents`, `ANALYZE document_permissions`, `ANALYZE transcription_versions`,
		`ANALYZE normalization_versions`, `ANALYZE segmentation_runs`, `ANALYZE classification_runs`,
		`ANALYZE document_segments`, `ANALYZE segment_classifications`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var smallRaw []byte
	if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+classificationCandidateSQL,
		user, []uuid.UUID{}, true, []string{"joy"}, false, []string{}, true, MaxStructuredDocuments+1, false, nil, nil).Scan(&smallRaw); err != nil {
		t.Fatal(err)
	}
	var small []struct {
		Plan struct {
			ActualRows      float64 `json:"Actual Rows"`
			LocalHitBlocks  int64   `json:"Local Hit Blocks"`
			LocalReadBlocks int64   `json:"Local Read Blocks"`
		} `json:"Plan"`
		ExecutionTime float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal(smallRaw, &small); err != nil || len(small) != 1 || small[0].Plan.ActualRows != MaxStructuredDocuments+1 {
		t.Fatalf("small indexed taxonomy source lost its bound: %+v %v", small, err)
	}
	t.Logf("synthetic indexed taxonomy source: 235 documents/235 segments, top %d, execution %.1f ms, local hits %d, local reads %d; not production latency", MaxStructuredDocuments+1, small[0].ExecutionTime, small[0].Plan.LocalHitBlocks, small[0].Plan.LocalReadBlocks)
	_, err := db.Exec(ctx, `INSERT INTO test_rows
		SELECT number,gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),$1::uuid
		FROM generate_series(236,2235) AS number`, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO documents SELECT document_id,'uploaded','visual','2025-01-01'::timestamptz+number*interval '1 second','1965-04-12'::date,'day' FROM test_rows WHERE number>235`,
		`INSERT INTO document_permissions SELECT document_id,owner_id FROM test_rows WHERE number>235`,
		`INSERT INTO transcription_versions SELECT trans_id,document_id,'succeeded','2026-01-01' FROM test_rows WHERE number>235`,
		`INSERT INTO normalization_versions SELECT norm_id,document_id,trans_id,'succeeded','2026-01-01' FROM test_rows WHERE number>235`,
		`INSERT INTO segmentation_runs SELECT seg_run_id,document_id,norm_id,'succeeded','2026-01-01',3 FROM test_rows WHERE number>235`,
		`INSERT INTO classification_runs SELECT class_id,document_id,seg_run_id,'succeeded','2026-01-01',3,'emotions-v2','themes-v2',
          '{"version":0,"hash":"legacy","emotions":{"joy":"legacy"},"themes":{},"complete":{"emotions":{"joy":"legacy"},"themes":{}}}'::jsonb FROM test_rows WHERE number>235`,
		`CREATE TEMP TABLE extra_segments AS SELECT f.class_id,f.seg_run_id,gen_random_uuid() AS segment_id FROM test_rows f CROSS JOIN generate_series(1,2) WHERE f.number>235`,
		`INSERT INTO document_segments SELECT seg_id,seg_run_id,'matched passage' FROM test_rows WHERE number>235`,
		`INSERT INTO document_segments SELECT segment_id,seg_run_id,'matched passage' FROM extra_segments`,
		`INSERT INTO segment_classifications SELECT f.class_id,f.seg_id,encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb FROM test_rows f WHERE f.number>235`,
		`INSERT INTO segment_classifications SELECT class_id,segment_id,encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb FROM extra_segments`,
		`ANALYZE documents`, `ANALYZE document_permissions`, `ANALYZE transcription_versions`,
		`ANALYZE normalization_versions`, `ANALYZE segmentation_runs`, `ANALYZE classification_runs`,
		`ANALYZE document_segments`, `ANALYZE segment_classifications`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var raw []byte
	err = db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+classificationCandidateSQL,
		user, []uuid.UUID{}, true, []string{"joy"}, false, []string{}, true, MaxStructuredDocuments+1, false, nil, nil).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	var plan []struct {
		Plan struct {
			NodeType        string  `json:"Node Type"`
			ActualRows      float64 `json:"Actual Rows"`
			LocalHitBlocks  int64   `json:"Local Hit Blocks"`
			LocalReadBlocks int64   `json:"Local Read Blocks"`
		} `json:"Plan"`
		ExecutionTime float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil || len(plan) != 1 || plan[0].Plan.ActualRows != MaxStructuredDocuments+1 {
		t.Fatalf("unexpected bounded synthetic query plan: %v %+v", err, plan)
	}
	t.Logf("synthetic indexed taxonomy source: 2,235 documents (204 current + 1 revoked initial, 2,000 older authorized, 30 hidden), 6,235 segments, top %d, execution %.1f ms, local hits %d, local reads %d; not production latency", MaxStructuredDocuments+1, plan[0].ExecutionTime, plan[0].Plan.LocalHitBlocks, plan[0].Plan.LocalReadBlocks)
	// Profile the actual per-label coverage SQL over the bounded authorized
	// window, not a copied approximation. An excerpt cap cannot supply the
	// negative evidence for the second label.
	store := PostgresClassifiedEvidence{DB: db}
	window, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: []string{"joy"}})
	if err != nil || len(window.Items) != MaxStructuredDocuments {
		t.Fatalf("synthetic authorized taxonomy window failed: %+v %v", window, err)
	}
	criteria, err := store.LoadClassificationCriteria(ctx, user, ClassificationEvidenceQuery{DocumentIDs: window.Items, Emotions: []string{"joy", "sadness"}})
	if err != nil || len(criteria) != 2*MaxStructuredDocuments {
		t.Fatalf("per-label completeness not bounded: %d %v", len(criteria), err)
	}
	query, args := tracer.sql, append([]any(nil), tracer.args...)
	matched, nonmatched := 0, 0
	for _, criterion := range criteria {
		if criterion.Criterion != ScoreEmotion {
			t.Fatal("unexpected criterion in indexed profile")
		}
		if criterion.Label == "joy" && criterion.Status == "matched" {
			matched++
		}
		if criterion.Label == "sadness" && criterion.Status == "not_matched" {
			nonmatched++
		}
	}
	if matched != MaxStructuredDocuments || nonmatched != MaxStructuredDocuments {
		t.Fatalf("missing/hidden/stale classification became proof: %d %d", matched, nonmatched)
	}
	if err := db.QueryRow(ctx, `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) `+query, args...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &plan); err != nil || len(plan) != 1 || plan[0].Plan.ActualRows != 2*MaxStructuredDocuments {
		t.Fatalf("unexpected per-label query plan: %+v %v", plan, err)
	}
	t.Logf("synthetic indexed per-label coverage: %d documents, joy matched and sadness complete-run nonmatched, %d rows, %.1f ms, local hits %d, local reads %d; not production latency", MaxStructuredDocuments, int(plan[0].Plan.ActualRows), plan[0].ExecutionTime, plan[0].Plan.LocalHitBlocks, plan[0].Plan.LocalReadBlocks)
}
