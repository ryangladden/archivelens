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

// The temporary tables shadow application tables on the one pool connection: never
// expire jobs in the database's application schema.
func TestExpireTimedOutRejectsLateHeartbeatWithPostgres(t *testing.T) {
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
	// If a connection is replaced, missing temp tables must fail closed rather
	// than resolving an unqualified name against application tables.
	config.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var fixtureBackend int
	for i, statement := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY, artifact_processing_state text DEFAULT 'queued', transcription_processing_state text DEFAULT 'running', normalization_processing_state text DEFAULT 'queued', segmentation_processing_state text DEFAULT 'queued', classification_processing_state text DEFAULT 'queued', embedding_processing_state text DEFAULT 'queued', updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE jobs (id uuid PRIMARY KEY, document_id uuid NOT NULL, job_type text NOT NULL, state text NOT NULL, current_attempt_id uuid NOT NULL, updated_at timestamptz DEFAULT now())`,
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
				t.Fatalf("temporary documents not visible immediately after creation: visible=%t err=%v", visible, err)
			}
		}
	}
	var insertBackend int
	var visible bool
	if err := pool.QueryRow(ctx, `SELECT pg_backend_pid(), to_regclass('pg_temp.documents') IS NOT NULL`).Scan(&insertBackend, &visible); err != nil || !visible || insertBackend != fixtureBackend {
		t.Fatalf("temporary documents not visible on original backend before insert: same_backend=%t visible=%t err=%v", insertBackend == fixtureBackend, visible, err)
	}
	store := NewPostgresStore(pool)
	jobID, documentID, oldID := uuid.New(), uuid.New(), uuid.New()
	controlJobID, controlDocumentID, controlID := uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{documentID, controlDocumentID} {
		if _, err := pool.Exec(ctx, `INSERT INTO documents (id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		job, document, attempt uuid.UUID
		expiry                 string
	}{
		{jobID, documentID, oldID, "-1 hour"},
		{controlJobID, controlDocumentID, controlID, "1 hour"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,'transcription','running',$3)`, row.job, row.document, row.attempt); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state,heartbeat_expires_at) VALUES ($1,$2,2,'running',now()+$3::interval)`, row.attempt, row.job, row.expiry); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO transcription_versions (attempt_id,status) VALUES ($1,'processing')`, row.attempt); err != nil {
			t.Fatal(err)
		}
	}
	queued, err := store.ExpireTimedOut(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || queued[0].JobID != jobID || queued[0].DocumentID != documentID || queued[0].JobType != "transcription" || queued[0].AttemptID == oldID {
		t.Fatalf("expected exactly one retry for expired job; got %d, correct identity: %t", len(queued), len(queued) == 1 && queued[0].JobID == jobID)
	}
	newID := queued[0].AttemptID
	var oldState, oldCode, oldMessage, outputState string
	var retryable, completed bool
	if err := pool.QueryRow(ctx, `SELECT a.state,a.retryable,a.error_code,a.error_message,a.completed_at IS NOT NULL,v.status FROM job_attempts a JOIN transcription_versions v ON v.attempt_id=a.id WHERE a.id=$1`, oldID).Scan(&oldState, &retryable, &oldCode, &oldMessage, &completed, &outputState); err != nil {
		t.Fatal(err)
	}
	if oldState != "timed_out" || !retryable || oldCode != "heartbeat_expired" || oldMessage != "Worker heartbeat expired." || !completed || outputState != "failed" {
		t.Fatalf("expired attempt: state=%s retryable=%t code=%s safe_message=%t completed=%t output=%s", oldState, retryable, oldCode, oldMessage == "Worker heartbeat expired.", completed, outputState)
	}
	checkCurrent := func() {
		t.Helper()
		var currentID uuid.UUID
		var jobState, attemptState, documentState string
		var number, count int
		var heartbeatSet bool
		err := pool.QueryRow(ctx, `SELECT j.current_attempt_id,j.state,a.state,a.attempt_number,a.last_heartbeat_at IS NOT NULL,d.transcription_processing_state FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id JOIN documents d ON d.id=j.document_id WHERE j.id=$1`, jobID).Scan(&currentID, &jobState, &attemptState, &number, &heartbeatSet, &documentState)
		if err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_attempts WHERE job_id=$1`, jobID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if currentID != newID || jobState != "queued" || attemptState != "queued" || number != 3 || heartbeatSet || documentState != "queued" || count != 2 {
			t.Fatalf("retry state: current=%t job=%s attempt=%s number=%d heartbeat=%t document=%s count=%d", currentID == newID, jobState, attemptState, number, heartbeatSet, documentState, count)
		}
	}
	checkCurrent()
	again, err := store.ExpireTimedOut(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("repeat expiry: %d retries, error: %v", len(again), err)
	}
	if err := store.Heartbeat(ctx, jobID, oldID); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("late heartbeat should be stale: %v", err)
	}
	checkCurrent()
	var oldHeartbeatSet bool
	if err := pool.QueryRow(ctx, `SELECT last_heartbeat_at IS NOT NULL FROM job_attempts WHERE id=$1`, oldID).Scan(&oldHeartbeatSet); err != nil || oldHeartbeatSet {
		t.Fatalf("late heartbeat modified old attempt: set=%t err=%v", oldHeartbeatSet, err)
	}
	var controlState, controlAttemptState, controlOutput string
	var controlCurrent uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT j.state,j.current_attempt_id,a.state,v.status FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id JOIN transcription_versions v ON v.attempt_id=a.id WHERE j.id=$1`, controlJobID).Scan(&controlState, &controlCurrent, &controlAttemptState, &controlOutput); err != nil {
		t.Fatal(err)
	}
	if controlState != "running" || controlCurrent != controlID || controlAttemptState != "running" || controlOutput != "processing" {
		t.Fatalf("unexpired attempt changed: job=%s current=%t attempt=%s output=%s", controlState, controlCurrent == controlID, controlAttemptState, controlOutput)
	}

	t.Run("fifth_automatic_attempt", func(t *testing.T) {
		terminalJob, terminalDocument, terminalAttempt := uuid.New(), uuid.New(), uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO documents (id) VALUES ($1)`, terminalDocument); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,'transcription','accepted',$3)`, terminalJob, terminalDocument, terminalAttempt); err != nil {
			t.Fatal(err)
		}
		for number := 1; number < 5; number++ {
			if _, err := pool.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,$3,'timed_out')`, uuid.New(), terminalJob, number); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state,heartbeat_expires_at) VALUES ($1,$2,5,'accepted',now()-interval '1 hour')`, terminalAttempt, terminalJob); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO transcription_versions (attempt_id,status) VALUES ($1,'processing')`, terminalAttempt); err != nil {
			t.Fatal(err)
		}
		queued, err := store.ExpireTimedOut(ctx)
		if err != nil || len(queued) != 0 {
			t.Fatalf("fifth attempt must not enqueue a sixth: retries=%d err=%v", len(queued), err)
		}
		checkTerminal := func() {
			t.Helper()
			var current uuid.UUID
			var jobState, attemptState, code, output, documentState string
			var count int
			var retryable, completed bool
			err := pool.QueryRow(ctx, `SELECT j.current_attempt_id,j.state,a.state,a.retryable,a.error_code,a.completed_at IS NOT NULL,v.status,d.transcription_processing_state FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id JOIN transcription_versions v ON v.attempt_id=a.id JOIN documents d ON d.id=j.document_id WHERE j.id=$1`, terminalJob).Scan(&current, &jobState, &attemptState, &retryable, &code, &completed, &output, &documentState)
			if err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_attempts WHERE job_id=$1`, terminalJob).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if current != terminalAttempt || jobState != "timed_out" || attemptState != "timed_out" || !retryable || code != "heartbeat_expired" || !completed || output != "failed" || documentState != "failed" || count != 5 {
				t.Fatalf("terminal expiry: current=%t job=%s attempt=%s retryable=%t code=%s completed=%t output=%s document=%s count=%d", current == terminalAttempt, jobState, attemptState, retryable, code, completed, output, documentState, count)
			}
		}
		checkTerminal()
		again, err := store.ExpireTimedOut(ctx)
		if err != nil || len(again) != 0 {
			t.Fatalf("repeat terminal expiry: retries=%d err=%v", len(again), err)
		}
		checkTerminal()
	})
}
