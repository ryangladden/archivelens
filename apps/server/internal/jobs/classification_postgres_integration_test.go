package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestClassificationPersistsSecondaryScoresAndRecomputesCoverageFromStoredRows(t *testing.T) {
	url := testingDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("test database configuration invalid")
	}
	config.MaxConns = 1 // Temporary fixture tables must remain visible to every transaction.
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer pool.Close()

	for _, statement := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY, classification_processing_state text NOT NULL DEFAULT 'queued', updated_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY, document_id uuid NOT NULL, status text NOT NULL, expected_segment_count integer NOT NULL, updated_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY, segmentation_run_id uuid NOT NULL, ordinal integer NOT NULL, content text NOT NULL)`,
		`CREATE TEMP TABLE jobs (id uuid PRIMARY KEY, document_id uuid NOT NULL, job_type text NOT NULL, state text NOT NULL, current_attempt_id uuid NOT NULL, updated_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TEMP TABLE job_attempts (id uuid PRIMARY KEY, job_id uuid NOT NULL, state text NOT NULL, completed_at timestamptz)`,
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY, document_id uuid NOT NULL, segmentation_run_id uuid NOT NULL, job_id uuid NOT NULL, attempt_id uuid NOT NULL UNIQUE, provider_type text NOT NULL, model text NOT NULL, model_version text NOT NULL, emotion_taxonomy_version text NOT NULL, theme_taxonomy_version text NOT NULL, configuration_version text NOT NULL, base_threshold double precision NOT NULL, theme_threshold double precision NOT NULL, expected_segment_count integer NOT NULL, taxonomy_manifest jsonb NOT NULL, status text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TEMP TABLE segment_classifications (id uuid PRIMARY KEY, classification_run_id uuid NOT NULL, segment_id uuid NOT NULL, content_sha256 text NOT NULL, base_emotions jsonb NOT NULL, base_scores jsonb NOT NULL, secondary_emotion text NOT NULL, secondary_bases jsonb NOT NULL, themes jsonb NOT NULL, theme_scores jsonb NOT NULL, secondary_scores jsonb, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE (classification_run_id, segment_id))`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal("isolated classification fixture unavailable")
		}
	}

	documentID, jobID, attemptID, segmentationRunID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	segmentIDs := []uuid.UUID{uuid.New(), uuid.New()}
	contents := []string{"A first assessed segment.", "A second assessed segment."}
	if _, err := pool.Exec(ctx, `INSERT INTO documents(id) VALUES ($1)`, documentID); err != nil {
		t.Fatal("classification fixture document insert failed")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO segmentation_runs(id,document_id,status,expected_segment_count) VALUES ($1,$2,'succeeded',2)`, segmentationRunID, documentID); err != nil {
		t.Fatal("classification fixture segmentation insert failed")
	}
	for i, id := range segmentIDs {
		if _, err := pool.Exec(ctx, `INSERT INTO document_segments(id,segmentation_run_id,ordinal,content) VALUES ($1,$2,$3,$4)`, id, segmentationRunID, i, contents[i]); err != nil {
			t.Fatal("classification fixture segment insert failed")
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO jobs(id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,'classification','accepted',$3)`, jobID, documentID, attemptID); err != nil {
		t.Fatal("classification fixture job insert failed")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO job_attempts(id,job_id,state) VALUES ($1,$2,'accepted')`, attemptID, jobID); err != nil {
		t.Fatal("classification fixture attempt insert failed")
	}

	base := validClassificationBatch()
	base.JobID, base.AttemptID, base.SegmentationRunID = jobID, attemptID, segmentationRunID
	base.TotalSegments = len(segmentIDs)
	first := base.Segments[0]
	first.SegmentID = segmentIDs[0]
	firstHash := sha256.Sum256([]byte(contents[0]))
	first.ContentSHA256 = hex.EncodeToString(firstHash[:])
	second := validClassificationBatch().Segments[0]
	second.SegmentID = segmentIDs[1]
	secondHash := sha256.Sum256([]byte(contents[1]))
	second.ContentSHA256 = hex.EncodeToString(secondHash[:])

	store := NewPostgresStore(pool)
	firstBatch := base
	firstBatch.Segments = []ClassificationResult{first}
	if err := store.RecordClassification(ctx, documentID, firstBatch); err != nil {
		t.Fatalf("persist first classification batch: %v", err)
	}
	var runID uuid.UUID
	var manifestJSON []byte
	if err := pool.QueryRow(ctx, `SELECT id,taxonomy_manifest FROM classification_runs WHERE attempt_id=$1`, attemptID).Scan(&runID, &manifestJSON); err != nil {
		t.Fatal("first classification run was not persisted")
	}
	var manifest TaxonomyManifest
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		t.Fatal("first classification manifest could not be read")
	}
	if _, ok := manifest.Complete["emotions"]["happy"]; ok {
		t.Fatal("partial batch established full-run secondary coverage")
	}
	var storedScores map[string]float64
	if err := pool.QueryRow(ctx, `SELECT secondary_scores FROM segment_classifications WHERE classification_run_id=$1 AND segment_id=$2`, runID, segmentIDs[0]).Scan(&storedScores); err != nil {
		t.Fatal("persisted secondary candidate scores could not be read")
	}
	if len(storedScores) != len(first.SecondaryScores) || storedScores["happy"] != 0.9 {
		t.Fatalf("persisted candidate scores mismatch: count=%d happy=%v", len(storedScores), storedScores["happy"])
	}

	// Simulate a pre-migration active row: its selected label remains present,
	// but its secondary candidate map is irrecoverably NULL until a resend.
	if _, err := pool.Exec(ctx, `UPDATE segment_classifications SET secondary_scores=NULL WHERE classification_run_id=$1 AND segment_id=$2`, runID, segmentIDs[0]); err != nil {
		t.Fatal("could not prepare legacy active-row fixture")
	}
	secondBatch := base
	secondBatch.Segments = []ClassificationResult{second}
	if err := store.RecordClassification(ctx, documentID, secondBatch); err != nil {
		t.Fatalf("persist second classification batch: %v", err)
	}
	var completeCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jsonb_object_keys((SELECT taxonomy_manifest->'complete'->'emotions' FROM classification_runs WHERE id=$1)) AS labels(label) WHERE label='happy'`, runID).Scan(&completeCount); err != nil || completeCount != 0 {
		t.Fatalf("legacy NULL candidate scores were treated as complete: count=%d err=%v", completeCount, err)
	}

	// A resent row upserts its persisted scores while full-run coverage is still
	// derived from both rows, not from this single incoming batch.
	first.SecondaryScores["happy"] = 0.8
	first.SecondaryScores["grateful"] = 0.9
	first.SecondaryEmotion = "grateful"
	first.SecondaryBases = []string{"joy"}
	firstBatch.Segments = []ClassificationResult{first}
	if err := store.RecordClassification(ctx, documentID, firstBatch); err != nil {
		t.Fatalf("resend classification row: %v", err)
	}
	var rowCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM segment_classifications WHERE classification_run_id=$1`, runID).Scan(&rowCount); err != nil || rowCount != 2 {
		t.Fatalf("resend created duplicate rows: count=%d err=%v", rowCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT secondary_scores FROM segment_classifications WHERE classification_run_id=$1 AND segment_id=$2`, runID, segmentIDs[0]).Scan(&storedScores); err != nil || storedScores["happy"] != 0.8 || storedScores["grateful"] != 0.9 {
		t.Fatalf("resend did not atomically replace candidate scores: happy=%v grateful=%v err=%v", storedScores["happy"], storedScores["grateful"], err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jsonb_object_keys((SELECT taxonomy_manifest->'complete'->'emotions' FROM classification_runs WHERE id=$1)) AS labels(label) WHERE label='happy'`, runID).Scan(&completeCount); err != nil || completeCount != 1 {
		t.Fatalf("resend lost persisted full-run coverage: count=%d err=%v", completeCount, err)
	}
	if err := store.CompleteClassification(ctx, documentID, jobID, attemptID); err != nil {
		t.Fatalf("complete fully persisted classification run: %v", err)
	}
	var runStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM classification_runs WHERE id=$1`, runID).Scan(&runStatus); err != nil || runStatus != "succeeded" {
		t.Fatalf("classification run not completed: status=%q err=%v", runStatus, err)
	}
}

func testingDatabaseURL(t *testing.T) string {
	t.Helper()
	url := ""
	// Kept local to this integration test so normal unit-test runs are skipped
	// rather than accidentally connecting to an implicit development database.
	if configured := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL"); configured != "" {
		url = configured
	}
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	return url
}
