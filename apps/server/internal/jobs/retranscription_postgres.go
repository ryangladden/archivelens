package jobs

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func (s *PostgresStore) StartRetranscription(ctx context.Context, userID, documentID uuid.UUID, keepRecoveredLines bool) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var permission, artifactState string
	err = tx.QueryRow(ctx, `SELECT p.permission,d.artifact_processing_state FROM documents d
		JOIN document_permissions p ON p.document_id=d.id AND p.user_id=$2
		WHERE d.id=$1 FOR UPDATE OF d`, documentID, userID).Scan(&permission, &artifactState)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return QueuedJob{}, ErrForbidden
	}
	if artifactState != "succeeded" {
		return QueuedJob{}, ErrInvalidState
	}
	var method string
	err = tx.QueryRow(ctx, `SELECT method FROM transcription_versions WHERE document_id=$1 AND status='succeeded'
		ORDER BY updated_at DESC,id DESC LIMIT 1`, documentID).Scan(&method)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && method != "paddleocr") {
		return QueuedJob{}, ErrInvalidState
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE document_id=$1
		AND state IN ('queued','dispatching','accepted','running'))`, documentID).Scan(&active); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if active {
		return QueuedJob{}, ErrProcessingActive
	}

	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "transcription", State: "queued"}
	if _, err = tx.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state,keep_recovered_lines)
		VALUES ($1,$2,'transcription','queued',$3)`, queued.JobID, documentID, keepRecoveredLines); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,1,'queued')`, queued.AttemptID, queued.JobID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET current_attempt_id=$2 WHERE id=$1`, queued.JobID, queued.AttemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET transcription_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}
