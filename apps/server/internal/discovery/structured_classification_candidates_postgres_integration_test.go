package discovery

import (
	"context"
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
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text)`,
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
		`INSERT INTO classification_runs SELECT class_id,document_id,seg_run_id,'succeeded','2026-01-01',1,'emotions-v2','themes-v2' FROM test_rows`,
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
}
