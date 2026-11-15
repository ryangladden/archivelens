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

func TestReconcileExpiredRetrySurvivesQueueFailureWithPostgres(t *testing.T) {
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
	// Missing temp tables must fail closed, never resolve to application tables.
	config.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var fixtureBackend int
	for i, statement := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY, artifact_processing_state text DEFAULT 'queued', transcription_processing_state text DEFAULT 'running', normalization_processing_state text DEFAULT 'queued', segmentation_processing_state text DEFAULT 'queued', classification_processing_state text DEFAULT 'queued', embedding_processing_state text DEFAULT 'queued', updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE jobs (id uuid PRIMARY KEY, document_id uuid NOT NULL, job_type text NOT NULL, state text NOT NULL, current_attempt_id uuid NOT NULL, created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE job_attempts (id uuid PRIMARY KEY, job_id uuid NOT NULL, attempt_number int NOT NULL, state text NOT NULL, heartbeat_expires_at timestamptz, last_heartbeat_at timestamptz, completed_at timestamptz, retryable bool, error_code text, error_message text)`,
		`CREATE TEMP TABLE transcription_versions (attempt_id uuid PRIMARY KEY, status text NOT NULL, updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE normalization_versions (attempt_id uuid PRIMARY KEY, status text NOT NULL, updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE segmentation_runs (attempt_id uuid PRIMARY KEY, status text NOT NULL, updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE embedding_runs (attempt_id uuid PRIMARY KEY, status text NOT NULL, updated_at timestamptz DEFAULT now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			var visible bool
			if err := pool.QueryRow(ctx, `SELECT pg_backend_pid(), to_regclass('pg_temp.documents') IS NOT NULL`).Scan(&fixtureBackend, &visible); err != nil || !visible {
				t.Fatalf("temp documents missing immediately after creation: visible=%t err=%v", visible, err)
			}
		}
	}
	var currentBackend int
	var visible bool
	if err := pool.QueryRow(ctx, `SELECT pg_backend_pid(), to_regclass('pg_temp.documents') IS NOT NULL`).Scan(&currentBackend, &visible); err != nil || !visible || currentBackend != fixtureBackend {
		t.Fatalf("temp documents missing before inserts: same_backend=%t visible=%t err=%v", currentBackend == fixtureBackend, visible, err)
	}

	jobID, documentID, oldID := uuid.New(), uuid.New(), uuid.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents (id) VALUES ($1)`, []any{documentID}},
		{`INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,'transcription','running',$3)`, []any{jobID, documentID, oldID}},
		{`INSERT INTO job_attempts (id,job_id,attempt_number,state,heartbeat_expires_at) VALUES ($1,$2,2,'running',now()-interval '1 hour')`, []any{oldID, jobID}},
		{`INSERT INTO transcription_versions (attempt_id,status) VALUES ($1,'processing')`, []any{oldID}},
	} {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	queueFailure := errors.New("queue unavailable")
	queue := &jobTestQueue{queueErr: queueFailure}
	service := NewService(store, &jobTestStorage{}, queue)
	err = service.Reconcile(ctx)
	var dispatchErr *QueueDispatchError
	if !errors.Is(err, queueFailure) || !errors.As(err, &dispatchErr) {
		t.Fatalf("expected identifiable dispatch failure: %v", err)
	}
	if len(queue.allQueued) != 1 {
		t.Fatalf("first reconciliation tried %d enqueues, want one", len(queue.allQueued))
	}
	retry := queue.allQueued[0]
	if retry.JobID != jobID || retry.AttemptID == oldID || retry.DocumentID != documentID || retry.JobType != "transcription" || dispatchErr.JobID != jobID || dispatchErr.AttemptID != retry.AttemptID || len(dispatchErr.FailedAttempts) != 1 || dispatchErr.FailedAttempts[0] != (DispatchFailure{JobID: jobID, AttemptID: retry.AttemptID}) {
		t.Fatal("dispatch failure did not identify the new attempt on the stable job")
	}
	checkDurable := func() {
		t.Helper()
		var current uuid.UUID
		var jobState, attemptState, oldState, oldCode, outputState, documentState string
		var count, number int
		var retryable bool
		err := pool.QueryRow(ctx, `SELECT j.current_attempt_id,j.state,a.state,a.attempt_number,old.state,old.retryable,old.error_code,v.status,d.transcription_processing_state FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id JOIN job_attempts old ON old.id=$2 JOIN transcription_versions v ON v.attempt_id=old.id JOIN documents d ON d.id=j.document_id WHERE j.id=$1`, jobID, oldID).Scan(&current, &jobState, &attemptState, &number, &oldState, &retryable, &oldCode, &outputState, &documentState)
		if err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_attempts WHERE job_id=$1`, jobID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if current != retry.AttemptID || jobState != "queued" || attemptState != "queued" || number != 3 || oldState != "timed_out" || !retryable || oldCode != "heartbeat_expired" || outputState != "failed" || documentState != "queued" || count != 2 {
			t.Fatalf("durable retry mismatch: current=%t job=%s attempt=%s number=%d old=%s retryable=%t code=%s output=%s document=%s count=%d", current == retry.AttemptID, jobState, attemptState, number, oldState, retryable, oldCode, outputState, documentState, count)
		}
		pending, err := store.PendingJobs(ctx)
		if err != nil || len(pending) != 1 || pending[0] != retry {
			t.Fatalf("pending retry not stable: count=%d same=%t err=%v", len(pending), len(pending) == 1 && pending[0] == retry, err)
		}
	}
	checkDurable()
	queue.queueErr = nil
	if err := service.Reconcile(ctx); err != nil {
		t.Fatalf("second reconciliation: %v", err)
	}
	if len(queue.allQueued) != 2 || queue.allQueued[1] != retry {
		t.Fatalf("recovered queue did not receive same attempt: calls=%d", len(queue.allQueued))
	}
	checkDurable() // Queued remains durable until a worker accepts it.
}
