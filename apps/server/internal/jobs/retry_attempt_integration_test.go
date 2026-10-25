package jobs

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFailedAttemptRetryAndRestartWithPostgres(t *testing.T) {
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
	config.MaxConns = 1 // temp tables must remain visible to store transactions
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, statement := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY, artifact_processing_state text DEFAULT 'failed', transcription_processing_state text DEFAULT 'failed', normalization_processing_state text DEFAULT 'failed', segmentation_processing_state text DEFAULT 'failed', classification_processing_state text DEFAULT 'failed', embedding_processing_state text DEFAULT 'failed', updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE jobs (id uuid PRIMARY KEY, document_id uuid NOT NULL, job_type text NOT NULL, state text NOT NULL, current_attempt_id uuid NOT NULL, updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE job_attempts (id uuid PRIMARY KEY, job_id uuid NOT NULL, attempt_number int NOT NULL, state text NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	for _, tc := range []struct {
		name, state string
		number      int
		bounded     bool
	}{
		{"bounded_failed", "failed", 4, true},
		{"bounded_timed_out", "timed_out", 4, true},
		{"exhausted", "failed", 5, true},
		{"restart", "timed_out", 6, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobID, documentID, attemptID := uuid.New(), uuid.New(), uuid.New()
			if _, err := pool.Exec(ctx, `INSERT INTO documents (id) VALUES ($1)`, documentID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,'embedding',$3,$4)`, jobID, documentID, tc.state, attemptID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,$3,$4)`, attemptID, jobID, tc.number, tc.state); err != nil {
				t.Fatal(err)
			}
			var queued QueuedJob
			var err error
			if tc.bounded {
				queued, err = store.RetryFailed(ctx, jobID, attemptID)
			} else {
				queued, err = store.RestartFailed(ctx, jobID, attemptID)
			}
			if tc.name == "exhausted" {
				if !errors.Is(err, ErrRetryExhausted) {
					t.Fatalf("want exhaustion, got %v", err)
				}
				var state string
				if err := pool.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, jobID).Scan(&state); err != nil || state != "failed" {
					t.Fatalf("exhausted retry changed job: %q, %v", state, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if queued.JobID != jobID || queued.DocumentID != documentID || queued.AttemptID == attemptID || queued.JobType != "embedding" {
				t.Fatalf("wrong queued job: %+v", queued)
			}
			var state, documentState string
			var number int
			if err := pool.QueryRow(ctx, `SELECT j.state,d.embedding_processing_state,a.attempt_number FROM jobs j JOIN documents d ON d.id=j.document_id JOIN job_attempts a ON a.id=j.current_attempt_id WHERE j.id=$1`, jobID).Scan(&state, &documentState, &number); err != nil {
				t.Fatal(err)
			}
			if state != "queued" || documentState != "queued" || number != tc.number+1 {
				t.Fatalf("state=%s document=%s attempt=%d", state, documentState, number)
			}
			if _, err := store.RetryFailed(ctx, jobID, attemptID); !errors.Is(err, ErrStaleAttempt) {
				t.Fatalf("stale retry: %v", err)
			}
		})
	}
}
