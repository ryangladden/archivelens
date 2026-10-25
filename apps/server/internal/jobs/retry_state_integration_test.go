package jobs

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A temporary table keeps this test isolated from real documents while exercising
// the identical state transition used by both bounded retries and restarts.
func TestMarkRetryQueuedWithPostgres(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `CREATE TEMP TABLE documents (
		id uuid PRIMARY KEY, artifact_processing_state text NOT NULL DEFAULT 'failed',
		transcription_processing_state text NOT NULL DEFAULT 'failed',
		normalization_processing_state text NOT NULL DEFAULT 'failed',
		segmentation_processing_state text NOT NULL DEFAULT 'failed',
		classification_processing_state text NOT NULL DEFAULT 'failed',
		embedding_processing_state text NOT NULL DEFAULT 'failed',
		updated_at timestamptz NOT NULL DEFAULT now()
	) ON COMMIT DROP`)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"artifacts", "transcription", "normalization", "segmentation", "classification", "embedding"} {
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO documents (id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
		if err := markRetryQueued(ctx, tx, id, stage); err != nil {
			t.Fatal(err)
		}
		var states [6]string
		err := tx.QueryRow(ctx, `SELECT artifact_processing_state,transcription_processing_state,
			normalization_processing_state,segmentation_processing_state,
			classification_processing_state,embedding_processing_state FROM documents WHERE id=$1`, id).Scan(
			&states[0], &states[1], &states[2], &states[3], &states[4], &states[5])
		if err != nil {
			t.Fatal(err)
		}
		for i, name := range []string{"artifacts", "transcription", "normalization", "segmentation", "classification", "embedding"} {
			want := "failed"
			if name == stage {
				want = "queued"
			}
			if states[i] != want {
				t.Fatalf("retrying %s changed %s to %s; want %s", stage, name, states[i], want)
			}
		}
	}
}
