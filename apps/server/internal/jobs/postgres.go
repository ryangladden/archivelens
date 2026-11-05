package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type PostgresStore struct{ db *pgxpool.Pool }

func NewPostgresStore(db *pgxpool.Pool) *PostgresStore { return &PostgresStore{db: db} }

func (s *PostgresStore) AdminJobs(ctx context.Context, limit int) ([]AdminJob, error) {
	rows, err := s.db.Query(ctx, `
		SELECT j.id,j.document_id,d.title,j.job_type,j.state,a.id,a.attempt_number,
			(j.state='failed' OR (j.state='timed_out' AND COALESCE(a.retryable,false))),a.error_message,j.updated_at
		FROM jobs j JOIN documents d ON d.id=j.document_id JOIN job_attempts a ON a.id=j.current_attempt_id
		ORDER BY j.updated_at DESC,j.id LIMIT $1`, limit)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []AdminJob{}
	for rows.Next() {
		var item AdminJob
		if err := rows.Scan(&item.ID, &item.DocumentID, &item.DocumentTitle, &item.JobType, &item.State, &item.AttemptID, &item.AttemptNumber, &item.Retryable, &item.ErrorMessage, &item.UpdatedAt); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) JobStatistics(ctx context.Context) ([]JobStatistic, error) {
	rows, err := s.db.Query(ctx, `SELECT job_type,state,count(*) FROM jobs GROUP BY job_type,state ORDER BY job_type,state`)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []JobStatistic{}
	for rows.Next() {
		var item JobStatistic
		if err := rows.Scan(&item.JobType, &item.State, &item.Count); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) RetryCandidate(ctx context.Context, jobID uuid.UUID) (uuid.UUID, error) {
	var attemptID uuid.UUID
	err := s.db.QueryRow(ctx, `SELECT a.id FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id WHERE j.id=$1 AND j.state IN ('failed','timed_out')`, jobID).Scan(&attemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return attemptID, diagnostics.At(err)
}

func (s *PostgresStore) RetryCandidates(ctx context.Context, jobType string) ([]QueuedJob, error) {
	rows, err := s.db.Query(ctx, `SELECT j.id,a.id,j.document_id,j.job_type FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id WHERE ($1='all' OR j.job_type=$1) AND j.state IN ('failed','timed_out') ORDER BY j.updated_at`, jobType)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []QueuedJob{}
	for rows.Next() {
		var item QueuedJob
		if err := rows.Scan(&item.JobID, &item.AttemptID, &item.DocumentID, &item.JobType); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) DispatchSources(ctx context.Context, jobID, attemptID uuid.UUID) (uuid.UUID, string, string, []DispatchSource, error) {
	var documentID uuid.UUID
	var jobType, state string
	err := s.db.QueryRow(ctx, `
		SELECT j.document_id, j.job_type, j.state
		FROM jobs j
		WHERE j.id = $1 AND j.current_attempt_id = $2
			AND j.state IN ('queued','dispatching','accepted','running')`, jobID, attemptID,
	).Scan(&documentID, &jobType, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", "", nil, ErrStaleAttempt
	}
	if err != nil {
		return uuid.Nil, "", "", nil, diagnostics.At(err)
	}
	if jobType == "normalization" || jobType == "segmentation" || jobType == "classification" || jobType == "embedding" {
		return documentID, jobType, state, []DispatchSource{}, nil
	}
	kind := "original"
	var artifactAttempt *uuid.UUID
	if jobType == "transcription" {
		if err := s.db.QueryRow(ctx, `SELECT current_attempt_id FROM jobs WHERE document_id=$1 AND job_type='artifacts' AND state='succeeded' ORDER BY updated_at DESC LIMIT 1`, documentID).Scan(&artifactAttempt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, "", "", nil, ErrNotFound
			}
			return uuid.Nil, "", "", nil, diagnostics.At(err)
		}
		var hasExtractedText bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM artifacts WHERE document_id=$1 AND kind='extracted_text' AND attempt_id=$2 AND state='available')`, documentID, artifactAttempt).Scan(&hasExtractedText); err != nil {
			return uuid.Nil, "", "", nil, diagnostics.At(err)
		}
		if hasExtractedText {
			kind = "extracted_text"
		} else {
			kind = "transcription_source"
		}
	}
	rows, err := s.db.Query(ctx, `SELECT object_key,kind,page_number,coalesce(source_filename,'') FROM artifacts WHERE document_id=$1 AND kind=$2 AND state='available' AND ($3::uuid IS NULL OR attempt_id=$3) ORDER BY page_number`, documentID, kind, artifactAttempt)
	if err != nil {
		return uuid.Nil, "", "", nil, diagnostics.At(err)
	}
	defer rows.Close()
	sources := []DispatchSource{}
	for rows.Next() {
		var source DispatchSource
		if err := rows.Scan(&source.ObjectKey, &source.Kind, &source.PageNumber, &source.Filename); err != nil {
			return uuid.Nil, "", "", nil, diagnostics.At(err)
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, "", "", nil, diagnostics.At(err)
	}
	if len(sources) == 0 {
		return uuid.Nil, "", "", nil, ErrNotFound
	}
	return documentID, jobType, state, sources, nil
}

func (s *PostgresStore) JobType(ctx context.Context, jobID, attemptID uuid.UUID) (string, error) {
	var jobType string
	err := s.db.QueryRow(ctx, `SELECT job_type FROM jobs WHERE id=$1 AND current_attempt_id=$2 AND state IN ('accepted','running','succeeded')`, jobID, attemptID).Scan(&jobType)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrStaleAttempt
	}
	return jobType, diagnostics.At(err)
}

func (s *PostgresStore) UpdateState(ctx context.Context, jobID uuid.UUID, update StateUpdate) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var documentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT document_id FROM jobs WHERE id=$1`, jobID).Scan(&documentID); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return diagnostics.At(err)
	}
	var lockedDocumentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return diagnostics.At(err)
	}

	command, err := tx.Exec(ctx, `
		UPDATE job_attempts a SET
			state = $3,
			worker_id = coalesce(nullif($4,''), worker_id),
			accepted_at = CASE WHEN $3 = 'accepted' THEN coalesce(accepted_at, now()) ELSE accepted_at END,
			started_at = CASE WHEN $3 = 'running' THEN coalesce(started_at, now()) ELSE started_at END,
			completed_at = CASE WHEN $3 IN ('failed','cancelled') THEN now() ELSE completed_at END,
			last_heartbeat_at = CASE WHEN $3 IN ('accepted','running') THEN now() ELSE last_heartbeat_at END,
			heartbeat_expires_at = CASE WHEN $3 IN ('accepted','running') THEN now() + interval '3 minutes' ELSE heartbeat_expires_at END,
			retryable = $5, error_code = nullif($6,''), error_message = nullif($7,'')
		FROM jobs j
		WHERE a.id = $2 AND a.job_id = $1 AND j.id = a.job_id AND j.current_attempt_id = a.id
			AND (
				($3 = 'accepted' AND j.state IN ('queued','dispatching')) OR
				($3 = 'running' AND j.state IN ('accepted','running')) OR
				($3 IN ('failed','cancelled') AND j.state IN ('queued','dispatching','accepted','running'))
			)`,
		jobID, update.AttemptID, update.State, update.WorkerID,
		update.Retryable, update.ErrorCode, update.ErrorMessage)
	if err != nil {
		return diagnostics.At(err)
	}
	if command.RowsAffected() != 1 {
		return ErrStaleAttempt
	}
	_, err = tx.Exec(ctx, `
		UPDATE jobs SET state = $2, updated_at = now() WHERE id = $1`, jobID, update.State)
	if err != nil {
		return diagnostics.At(err)
	}
	if update.State == "accepted" || update.State == "running" {
		_, err = tx.Exec(ctx, `
			UPDATE documents d SET
				artifact_processing_state = CASE WHEN j.job_type = 'artifacts' THEN 'processing' ELSE d.artifact_processing_state END,
				transcription_processing_state = CASE WHEN j.job_type = 'transcription' THEN 'processing' ELSE d.transcription_processing_state END,
				normalization_processing_state = CASE WHEN j.job_type = 'normalization' THEN 'processing' ELSE d.normalization_processing_state END,
				segmentation_processing_state = CASE WHEN j.job_type = 'segmentation' THEN 'processing' ELSE d.segmentation_processing_state END,
				classification_processing_state = CASE WHEN j.job_type = 'classification' THEN 'processing' ELSE d.classification_processing_state END,
				embedding_processing_state = CASE WHEN j.job_type = 'embedding' THEN 'processing' ELSE d.embedding_processing_state END,
				updated_at = now()
			FROM jobs j WHERE j.id = $1 AND d.id = j.document_id`, jobID)
	} else if update.State == "failed" {
		_, err = tx.Exec(ctx, `
			UPDATE documents d SET
				artifact_processing_state = CASE WHEN j.job_type = 'artifacts' THEN 'failed' ELSE d.artifact_processing_state END,
				transcription_processing_state = CASE WHEN j.job_type = 'transcription' THEN 'failed' ELSE d.transcription_processing_state END,
				normalization_processing_state = CASE WHEN j.job_type = 'normalization' THEN 'failed' ELSE d.normalization_processing_state END,
				segmentation_processing_state = CASE WHEN j.job_type = 'segmentation' THEN 'failed' ELSE d.segmentation_processing_state END,
				classification_processing_state = CASE WHEN j.job_type = 'classification' THEN 'failed' ELSE d.classification_processing_state END,
				embedding_processing_state = CASE WHEN j.job_type = 'embedding' THEN 'failed' ELSE d.embedding_processing_state END,
				updated_at = now()
			FROM jobs j WHERE j.id = $1 AND d.id = j.document_id`, jobID)
		if err == nil {
			_, err = tx.Exec(ctx, `
			UPDATE transcription_versions SET status = 'failed', updated_at = now()
			WHERE job_id = $1 AND attempt_id = $2`, jobID, update.AttemptID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE normalization_versions SET status='failed', updated_at=now() WHERE job_id=$1 AND attempt_id=$2`, jobID, update.AttemptID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='failed', updated_at=now() WHERE job_id=$1 AND attempt_id=$2`, jobID, update.AttemptID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE classification_runs SET status='failed', updated_at=now() WHERE job_id=$1 AND attempt_id=$2`, jobID, update.AttemptID)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE embedding_runs SET status='failed', updated_at=now() WHERE job_id=$1 AND attempt_id=$2`, jobID, update.AttemptID)
		}
	}
	if err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) Heartbeat(ctx context.Context, jobID, attemptID uuid.UUID) error {
	command, err := s.db.Exec(ctx, `
		UPDATE job_attempts a SET last_heartbeat_at = now(), heartbeat_expires_at = now() + interval '3 minutes'
		FROM jobs j
		WHERE a.id = $2 AND a.job_id = $1 AND j.id = a.job_id
			AND j.current_attempt_id = a.id AND j.state IN ('accepted','running')`, jobID, attemptID)
	if err != nil {
		return diagnostics.At(err)
	}
	if command.RowsAffected() != 1 {
		return ErrStaleAttempt
	}
	return nil
}

func (s *PostgresStore) JobDocument(ctx context.Context, jobID, attemptID uuid.UUID) (uuid.UUID, error) {
	var documentID uuid.UUID
	err := s.db.QueryRow(ctx, `
		SELECT document_id FROM jobs
		WHERE id = $1 AND current_attempt_id = $2 AND job_type = 'artifacts'
			AND state IN ('accepted','running')`,
		jobID, attemptID).Scan(&documentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrStaleAttempt
	}
	return documentID, diagnostics.At(err)
}

func (s *PostgresStore) CompletionDocument(ctx context.Context, jobID, attemptID uuid.UUID) (uuid.UUID, error) {
	var documentID uuid.UUID
	err := s.db.QueryRow(ctx, `
		SELECT document_id FROM jobs
		WHERE id = $1 AND current_attempt_id = $2 AND job_type = 'artifacts'
			AND state IN ('accepted','running','succeeded')`,
		jobID, attemptID).Scan(&documentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrStaleAttempt
	}
	return documentID, diagnostics.At(err)
}

func (s *PostgresStore) RecordArtifact(ctx context.Context, jobID, attemptID uuid.UUID, artifact ArtifactInput, info platformstorage.ObjectInfo) error {
	var documentID uuid.UUID
	if err := s.db.QueryRow(ctx, `
		SELECT document_id FROM jobs WHERE id = $1 AND current_attempt_id = $2`,
		jobID, attemptID).Scan(&documentID); err != nil {
		return ErrStaleAttempt
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO artifacts (id, document_id, kind, object_key, mime_type, byte_size, etag, state, page_number, attempt_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'available',$8,$9)
		ON CONFLICT (document_id, kind, page_number, attempt_id) WHERE attempt_id IS NOT NULL DO UPDATE SET
			object_key = EXCLUDED.object_key, mime_type = EXCLUDED.mime_type,
			byte_size = EXCLUDED.byte_size, etag = EXCLUDED.etag,
			state = 'available', updated_at = now()`,
		uuid.New(), documentID, artifact.Kind, artifact.ObjectKey,
		artifact.MIMEType, info.Size, info.ETag, artifact.PageNumber, attemptID)
	return diagnostics.At(err)
}

func (s *PostgresStore) RequiredArtifacts(ctx context.Context, jobID, attemptID uuid.UUID) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT a.kind || ':' || a.page_number, a.object_key FROM artifacts a
		JOIN jobs j ON j.document_id = a.document_id
		WHERE j.id = $1 AND j.current_attempt_id = $2
			AND a.kind IN ('original','normalized_pdf','thumbnail','preview','transcription_source','extracted_text','continuous_html')
			AND a.state = 'available'
			AND ((a.kind = 'original' AND a.attempt_id IS NULL) OR (a.kind <> 'original' AND a.attempt_id=$2))`, jobID, attemptID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var kind, key string
		if err := rows.Scan(&kind, &key); err != nil {
			return nil, diagnostics.At(err)
		}
		result[kind] = key
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) CompleteArtifactJob(ctx context.Context, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var documentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT document_id FROM jobs WHERE id=$1`, jobID).Scan(&documentID); errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	var lockedDocumentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	var state string
	err = tx.QueryRow(ctx, `
		SELECT document_id, state FROM jobs
		WHERE id = $1 AND current_attempt_id = $2 AND job_type = 'artifacts' FOR UPDATE`, jobID, attemptID,
	).Scan(&documentID, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if state != "accepted" && state != "running" && state != "succeeded" {
		return QueuedJob{}, ErrStaleAttempt
	}

	if state != "succeeded" {
		if _, err = tx.Exec(ctx, `
			UPDATE job_attempts SET state = 'succeeded', completed_at = now() WHERE id = $1`, attemptID); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE jobs SET state = 'succeeded', updated_at = now() WHERE id = $1`, jobID); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
	}

	queued := QueuedJob{DocumentID: documentID, JobType: "transcription"}
	err = tx.QueryRow(ctx, `
		SELECT id, current_attempt_id FROM jobs
		WHERE document_id = $1 AND job_type = 'transcription'
		ORDER BY created_at DESC LIMIT 1`, documentID,
	).Scan(&queued.JobID, &queued.AttemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		queued.JobID = uuid.New()
		queued.AttemptID = uuid.New()
		if _, err = tx.Exec(ctx, `
			INSERT INTO jobs (id, document_id, job_type, state, current_attempt_id)
			VALUES ($1, $2, 'transcription', 'queued', NULL)`, queued.JobID, documentID); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO job_attempts (id, job_id, attempt_number, state)
			VALUES ($1, $2, 1, 'queued')`, queued.AttemptID, queued.JobID); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE jobs SET current_attempt_id = $2 WHERE id = $1`, queued.JobID, queued.AttemptID); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}

	if _, err = tx.Exec(ctx, `
		UPDATE documents SET artifact_processing_state = 'succeeded',
			transcription_processing_state = 'queued', updated_at = now()
		WHERE id = $1`, documentID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}

const upsertTranscriptionSpanSQL = `
	INSERT INTO document_spans
		(id, transcription_version_id, ordinal, reading_order, span_type, original_transcription, content, confidence, source_geometry)
	VALUES ($1,$2,$3,$3::integer,$4,$5,$5,$6,$7)
	ON CONFLICT (transcription_version_id, ordinal) DO UPDATE SET
		original_transcription = EXCLUDED.original_transcription,
		confidence = EXCLUDED.confidence,
		source_geometry = EXCLUDED.source_geometry,
		updated_at = now()
	RETURNING id`

func (s *PostgresStore) RecordTranscription(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input TranscriptionInput) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var jobDocumentID, sourceArtifactID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT j.document_id, a.id
		FROM jobs j
		JOIN artifacts a ON a.document_id = j.document_id AND a.kind IN ('transcription_source','extracted_text') AND a.page_number=1 AND a.state = 'available'
		JOIN jobs artifact_job ON artifact_job.document_id=j.document_id AND artifact_job.job_type='artifacts' AND artifact_job.state='succeeded' AND a.attempt_id=artifact_job.current_attempt_id
		WHERE j.id = $1 AND j.current_attempt_id = $2 AND j.job_type = 'transcription'
		  AND j.state IN ('accepted','running')
		ORDER BY (a.kind='extracted_text') DESC LIMIT 1`, jobID, attemptID).Scan(&jobDocumentID, &sourceArtifactID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleAttempt
	}
	if err != nil {
		return diagnostics.At(err)
	}
	if jobDocumentID != documentID {
		return ErrStaleAttempt
	}

	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO transcription_versions
			(id, document_id, source_artifact_id, job_id, attempt_id, method, provider_type, model, model_version, configuration_version, expected_span_count, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'processing')
		ON CONFLICT (attempt_id) DO UPDATE SET
			method = EXCLUDED.method,
			provider_type = EXCLUDED.provider_type,
			model = EXCLUDED.model,
			model_version = EXCLUDED.model_version,
			configuration_version = EXCLUDED.configuration_version,
			expected_span_count = EXCLUDED.expected_span_count,
			status = 'processing',
			updated_at = now()
		RETURNING id`, uuid.New(), documentID, sourceArtifactID, jobID, attemptID, input.Method,
		input.ProviderType, input.Model, input.ModelVersion, input.ConfigurationVersion, input.TotalSpans).Scan(&versionID)
	if err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		DELETE FROM document_spans
		WHERE transcription_version_id = $1 AND ordinal >= $2 AND recovered_line_id IS NULL`, versionID, input.TotalSpans); err != nil {
		return diagnostics.At(err)
	}

	for _, span := range input.Spans {
		geometry, err := json.Marshal(span.SourceGeometry)
		if err != nil {
			return diagnostics.At(fmt.Errorf("marshal span geometry: %w", err))
		}
		var spanID uuid.UUID
		err = tx.QueryRow(ctx, upsertTranscriptionSpanSQL, uuid.New(), versionID, span.Ordinal, span.SpanType,
			span.OriginalTranscription, span.Confidence, geometry).Scan(&spanID)
		if err != nil {
			return diagnostics.At(err)
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO pages (id, document_id, page_number) VALUES ($1,$2,$3)
			ON CONFLICT (document_id, page_number) DO NOTHING`, uuid.New(), documentID, span.PageNumber)
		if err != nil {
			return diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `DELETE FROM page_spans WHERE span_id = $1`, spanID); err != nil {
			return diagnostics.At(err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO page_spans (page_id, span_id, ordinal_on_page)
			SELECT p.id, $1, $2 FROM pages p WHERE p.document_id = $3 AND p.page_number = $4
			ON CONFLICT (page_id, span_id) DO UPDATE SET ordinal_on_page = EXCLUDED.ordinal_on_page`,
			spanID, span.Ordinal, documentID, span.PageNumber)
		if err != nil {
			return diagnostics.At(err)
		}
	}

	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) CompleteTranscription(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var lockedDocumentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}

	var state string
	err = tx.QueryRow(ctx, `
		SELECT j.state FROM jobs j
		JOIN transcription_versions v ON v.job_id = j.id AND v.attempt_id = $2
		WHERE j.id = $1 AND j.current_attempt_id = $2 AND j.document_id = $3
		  AND j.job_type = 'transcription' AND v.expected_span_count IS NOT NULL AND EXISTS (
			SELECT 1 FROM document_spans s WHERE s.transcription_version_id = v.id AND s.recovered_line_id IS NULL
			HAVING count(*) = v.expected_span_count
			   AND min(s.ordinal) = 0
			   AND max(s.ordinal) = v.expected_span_count - 1
		  )
		FOR UPDATE`, jobID, attemptID, documentID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrInvalidArtifact
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if state != "accepted" && state != "running" && state != "succeeded" {
		return QueuedJob{}, ErrStaleAttempt
	}

	if _, err = tx.Exec(ctx, `
		UPDATE transcription_versions SET status = 'succeeded', updated_at = now()
		WHERE job_id = $1 AND attempt_id = $2`, jobID, attemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	// Rehydrate confirmed user lines into a new machine version without changing
	// earlier machine spans or user-owned text.
	if _, err = tx.Exec(ctx, `
		INSERT INTO document_spans (id, transcription_version_id, ordinal, reading_order,
			span_type, original_transcription, content, source_geometry, recovered_line_id)
		SELECT gen_random_uuid(), v.id,
			v.expected_span_count + row_number() OVER (ORDER BY r.created_at, r.id) - 1,
			r.reading_order, 'visual_line', r.content, r.content,
			jsonb_build_object('unit', 'relative', 'points', r.polygon), r.id
		FROM transcription_versions v
		JOIN document_recovered_lines r ON r.document_id=v.document_id
		JOIN jobs j ON j.id=v.job_id AND j.keep_recovered_lines
		WHERE v.job_id=$1 AND v.attempt_id=$2
		ON CONFLICT (transcription_version_id, recovered_line_id)
		WHERE recovered_line_id IS NOT NULL DO NOTHING`, jobID, attemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO page_spans (page_id, span_id, ordinal_on_page)
		SELECT p.id, s.id, s.ordinal FROM transcription_versions v
		JOIN document_spans s ON s.transcription_version_id=v.id AND s.recovered_line_id IS NOT NULL
		JOIN document_recovered_lines r ON r.id=s.recovered_line_id
		JOIN pages p ON p.document_id=v.document_id AND p.page_number=r.page_number
		WHERE v.job_id=$1 AND v.attempt_id=$2
		ON CONFLICT (page_id, span_id) DO NOTHING`, jobID, attemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		UPDATE job_attempts SET state = 'succeeded', completed_at = now()
		WHERE id = $1 AND state <> 'succeeded'`, attemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state = 'succeeded', updated_at = now() WHERE id = $1`, jobID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		UPDATE documents SET transcription_processing_state = 'succeeded',
			normalization_processing_state = 'queued', updated_at = now()
		WHERE id = $1`, documentID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	queued, err := createFollowingJob(ctx, tx, documentID, "normalization")
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}

func createFollowingJob(ctx context.Context, tx pgx.Tx, documentID uuid.UUID, jobType string) (QueuedJob, error) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: jobType, State: "queued"}
	if _, err := tx.Exec(ctx, `INSERT INTO jobs (id,document_id,job_type,state,current_attempt_id) VALUES ($1,$2,$3,'queued',NULL)`, queued.JobID, documentID, jobType); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,1,'queued')`, queued.AttemptID, queued.JobID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET current_attempt_id=$2 WHERE id=$1`, queued.JobID, queued.AttemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}

func (s *PostgresStore) ProcessingInput(ctx context.Context, jobID, attemptID uuid.UUID) (ProcessingInput, error) {
	var input ProcessingInput
	var jobType string
	err := s.db.QueryRow(ctx, `SELECT document_id,job_type FROM jobs WHERE id=$1 AND current_attempt_id=$2 AND state IN ('queued','dispatching','accepted','running')`, jobID, attemptID).Scan(&input.DocumentID, &jobType)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProcessingInput{}, ErrStaleAttempt
	}
	if err != nil {
		return ProcessingInput{}, diagnostics.At(err)
	}
	var query string
	switch jobType {
	case "normalization":
		query = `SELECT v.id,v.method,s.id,s.ordinal,s.content,page.page_number FROM transcription_versions v JOIN document_spans s ON s.transcription_version_id=v.id LEFT JOIN LATERAL (SELECT min(p.page_number) AS page_number FROM page_spans ps JOIN pages p ON p.id=ps.page_id WHERE ps.span_id=s.id) page ON true WHERE v.document_id=$1 AND v.status='succeeded' AND v.id=(SELECT id FROM transcription_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) ORDER BY s.reading_order,s.ordinal`
	case "segmentation":
		query = `SELECT n.id,v.method,s.id,s.ordinal,COALESCE(sn.reviewed_content,sn.normalized_content,s.content),page.page_number FROM normalization_versions n JOIN transcription_versions v ON v.id=n.transcription_version_id JOIN document_spans s ON s.transcription_version_id=v.id LEFT JOIN span_normalizations sn ON sn.normalization_version_id=n.id AND sn.span_id=s.id LEFT JOIN LATERAL (SELECT min(p.page_number) AS page_number FROM page_spans ps JOIN pages p ON p.id=ps.page_id WHERE ps.span_id=s.id) page ON true WHERE n.document_id=$1 AND n.status='succeeded' AND n.id=(SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) AND (sn.span_id IS NOT NULL OR s.recovered_line_id IS NOT NULL) ORDER BY s.reading_order,s.ordinal`
	default:
		return ProcessingInput{}, ErrInvalidState
	}
	rows, err := s.db.Query(ctx, query, input.DocumentID)
	if err != nil {
		return ProcessingInput{}, diagnostics.At(err)
	}
	defer rows.Close()
	for rows.Next() {
		var versionID uuid.UUID
		var sourceMethod string
		var span TextSpan
		if err := rows.Scan(&versionID, &sourceMethod, &span.ID, &span.Ordinal, &span.Content, &span.PageNumber); err != nil {
			return ProcessingInput{}, diagnostics.At(err)
		}
		if input.VersionID == uuid.Nil {
			input.VersionID = versionID
			input.SourceMethod = sourceMethod
		}
		if versionID != input.VersionID || sourceMethod != input.SourceMethod {
			return ProcessingInput{}, ErrInvalidArtifact
		}
		input.Spans = append(input.Spans, span)
	}
	if err := rows.Err(); err != nil {
		return ProcessingInput{}, diagnostics.At(err)
	}
	if input.VersionID == uuid.Nil || len(input.Spans) == 0 {
		return ProcessingInput{}, ErrInvalidArtifact
	}
	return input, nil
}

func (s *PostgresStore) RecordNormalization(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input NormalizationInput) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var transcriptionVersionID uuid.UUID
	var sourceMethod string
	err = tx.QueryRow(ctx, `SELECT v.id,v.method FROM jobs j JOIN transcription_versions v ON v.document_id=j.document_id AND v.status='succeeded' WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.document_id=$3 AND j.job_type='normalization' AND j.state IN ('accepted','running') ORDER BY v.updated_at DESC LIMIT 1`, jobID, attemptID, documentID).Scan(&transcriptionVersionID, &sourceMethod)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleAttempt
	}
	if err != nil {
		return diagnostics.At(err)
	}
	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO normalization_versions (id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'processing') ON CONFLICT (attempt_id) DO UPDATE SET provider_type=EXCLUDED.provider_type,model=EXCLUDED.model,model_version=EXCLUDED.model_version,configuration_version=EXCLUDED.configuration_version,prompt_version=EXCLUDED.prompt_version,expected_span_count=EXCLUDED.expected_span_count,status='processing',updated_at=now() RETURNING id`, uuid.New(), documentID, transcriptionVersionID, jobID, attemptID, input.ProviderType, input.Model, input.ModelVersion, input.ConfigurationVersion, input.PromptVersion, input.TotalSpans).Scan(&versionID)
	if err != nil {
		return diagnostics.At(err)
	}
	for _, span := range input.Spans {
		var source string
		err = tx.QueryRow(ctx, `SELECT content FROM document_spans WHERE id=$1 AND transcription_version_id=$2`, span.SpanID, transcriptionVersionID).Scan(&source)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidArtifact
		}
		if err != nil {
			return diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO span_normalizations (normalization_version_id,span_id,normalized_content) VALUES ($1,$2,$3) ON CONFLICT (normalization_version_id,span_id) DO UPDATE SET normalized_content=EXCLUDED.normalized_content,updated_at=now()`, versionID, span.SpanID, span.NormalizedContent); err != nil {
			return diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE span_normalizations SET reviewed_content=NULL WHERE normalization_version_id=$1 AND span_id=$2`, versionID, span.SpanID); err != nil {
			return diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `DELETE FROM document_suggestions WHERE normalization_version_id=$1 AND span_id=$2 AND state='proposed' AND source='machine'`, versionID, span.SpanID); err != nil {
			return diagnostics.At(err)
		}
		sourceRunes := []rune(source)
		normalizedRunes := []rune(span.NormalizedContent)
		for _, suggestion := range span.Suggestions {
			if !allowsSuggestionForSource(sourceMethod, suggestion.Type) {
				return ErrInvalidArtifact
			}
			if suggestion.SourceOffset > len(sourceRunes) || suggestion.SourceLength > len(sourceRunes)-suggestion.SourceOffset || string(sourceRunes[suggestion.SourceOffset:suggestion.SourceOffset+suggestion.SourceLength]) != suggestion.OriginalText {
				return ErrInvalidArtifact
			}
			if suggestion.ContentOffset > len(normalizedRunes) || suggestion.ContentLength > len(normalizedRunes)-suggestion.ContentOffset {
				return ErrInvalidArtifact
			}
			options := suggestion.Options
			if options == nil {
				options = []SuggestionOption{}
			}
			encodedOptions, marshalErr := json.Marshal(options)
			if marshalErr != nil {
				return diagnostics.At(marshalErr)
			}
			_, err = tx.Exec(ctx, `INSERT INTO document_suggestions (id,document_id,normalization_version_id,span_id,suggestion_type,source_offset,source_length,content_offset,content_length,original_text,suggested_text,confidence,options) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT DO NOTHING`, uuid.New(), documentID, versionID, span.SpanID, suggestion.Type, suggestion.SourceOffset, suggestion.SourceLength, suggestion.ContentOffset, suggestion.ContentLength, suggestion.OriginalText, suggestion.SuggestedText, suggestion.Confidence, encodedOptions)
			if err != nil {
				return diagnostics.At(err)
			}
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}

func selectedSuggestionOption(raw []byte, fallback, choice string) (string, error) {
	var options []SuggestionOption
	if err := json.Unmarshal(raw, &options); err != nil {
		return "", diagnostics.At(err)
	}
	if len(options) == 0 {
		if choice != "" && choice != fallback {
			return "", ErrInvalidSuggestion
		}
		return fallback, nil
	}
	for _, option := range options {
		if option.Text == choice {
			return option.Text, nil
		}
	}
	return "", ErrInvalidSuggestion
}

func (s *PostgresStore) ReviewSuggestion(ctx context.Context, userID, documentID, suggestionID uuid.UUID, input SuggestionReviewInput) (SuggestionReviewResult, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var normalizationState string
	err = tx.QueryRow(ctx, `SELECT normalization_processing_state FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&normalizationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	var permission string
	err = tx.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2 FOR SHARE`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return SuggestionReviewResult{}, ErrForbidden
	}
	if normalizationState == "queued" || normalizationState == "processing" {
		return SuggestionReviewResult{}, ErrInvalidState
	}
	var normalizationVersionID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT normalization_version_id FROM document_suggestions WHERE id=$1 AND document_id=$2`, suggestionID, documentID).Scan(&normalizationVersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	if err = tx.QueryRow(ctx, `SELECT id FROM normalization_versions WHERE id=$1 AND document_id=$2 FOR UPDATE`, normalizationVersionID, documentID).Scan(&normalizationVersionID); errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrNotFound
	} else if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}

	var result SuggestionReviewResult
	var spanID uuid.UUID
	var state, source, suggestedText, originalText, suggestionType string
	var optionJSON []byte
	var contentOffset, contentLength int
	err = tx.QueryRow(ctx, `
		SELECT suggestion.id,suggestion.normalization_version_id,suggestion.span_id,
			suggestion.suggestion_type::text,suggestion.state::text,suggestion.source,suggestion.suggested_text,suggestion.original_text,
			COALESCE(suggestion.content_offset,-1),COALESCE(suggestion.content_length,-1),suggestion.options
		FROM document_suggestions suggestion
		JOIN normalization_versions normalization ON normalization.id=suggestion.normalization_version_id
		WHERE suggestion.id=$1 AND suggestion.document_id=$2
			AND normalization.status='succeeded'
			AND normalization.id=(SELECT id FROM normalization_versions WHERE document_id=$2 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		FOR UPDATE OF suggestion`, suggestionID, documentID).Scan(
		&result.SuggestionID, &normalizationVersionID, &spanID, &suggestionType, &state, &source, &suggestedText, &originalText, &contentOffset, &contentLength, &optionJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	if input.Action == "change_person" {
		if state != "accepted" || suggestionType != "person" || input.PersonID == nil {
			return SuggestionReviewResult{}, ErrInvalidState
		}
		if err = tx.QueryRow(ctx, `SELECT COALESCE(reviewed_content,normalized_content) FROM span_normalizations WHERE normalization_version_id=$1 AND span_id=$2`, normalizationVersionID, spanID).Scan(&result.Content); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		var canSeePerson bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2)`, *input.PersonID, userID).Scan(&canSeePerson); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		if !canSeePerson {
			return SuggestionReviewResult{}, ErrNotFound
		}
		if _, err = tx.Exec(ctx, `INSERT INTO persons_documents (person_id,document_id,role) VALUES ($1,$2,'mention') ON CONFLICT (person_id,document_id) DO NOTHING`, *input.PersonID, documentID); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE document_suggestions SET person_id=$2,reviewed_by=$3,reviewed_at=now() WHERE id=$1 AND state='accepted'`, suggestionID, *input.PersonID, userID); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		alias := strings.TrimSpace(originalText)
		if len([]rune(alias)) <= 200 && alias != "" && !strings.ContainsAny(alias, "\n\r") {
			if _, err = tx.Exec(ctx, `INSERT INTO person_aliases (id,user_id,person_id,alias)
				SELECT $1,$2,p.id,$4 FROM persons p WHERE p.id=$3
				AND lower($4) NOT IN (lower(trim(p.first_name || ' ' || p.last_name)),lower(p.first_name),lower(p.last_name))
				ON CONFLICT DO NOTHING`, uuid.New(), userID, *input.PersonID, alias); err != nil {
				return SuggestionReviewResult{}, diagnostics.At(err)
			}
		}
		result.State = "accepted"
		return result, diagnostics.At(tx.Commit(ctx))
	}
	if state != "proposed" {
		return SuggestionReviewResult{}, ErrInvalidState
	}
	if contentOffset < 0 || contentLength < 0 {
		return SuggestionReviewResult{}, ErrInvalidState
	}

	var currentContent string
	err = tx.QueryRow(ctx, `SELECT COALESCE(reviewed_content,normalized_content) FROM span_normalizations WHERE normalization_version_id=$1 AND span_id=$2 FOR UPDATE`, normalizationVersionID, spanID).Scan(&currentContent)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionReviewResult{}, ErrInvalidState
	}
	if err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	currentRunes := []rune(currentContent)
	if contentOffset > len(currentRunes) || contentLength > len(currentRunes)-contentOffset {
		return SuggestionReviewResult{}, ErrInvalidState
	}
	result.Content = currentContent
	result.State = "rejected"
	if input.Action == "reject" {
		if _, err = tx.Exec(ctx, `UPDATE document_suggestions SET state='rejected',reviewed_by=$2,reviewed_at=now() WHERE id=$1`, suggestionID, userID); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		return result, nil
	}
	if input.Action == "accept_person" {
		if suggestionType != "person" || input.PersonID == nil {
			return SuggestionReviewResult{}, ErrInvalidSuggestion
		}
		var canSeePerson bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2)`, *input.PersonID, userID).Scan(&canSeePerson); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		if !canSeePerson {
			return SuggestionReviewResult{}, ErrNotFound
		}
		if _, err = tx.Exec(ctx, `INSERT INTO persons_documents (person_id,document_id,role) VALUES ($1,$2,'mention') ON CONFLICT (person_id,document_id) DO NOTHING`, *input.PersonID, documentID); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE document_suggestions SET state='accepted',person_id=$2,reviewed_by=$3,reviewed_at=now() WHERE id=$1`, suggestionID, *input.PersonID, userID); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		// Learn a name only after an explicit person-link decision. Aliases belong to the
		// reviewer, not to every user with access to the shared Person.
		alias := strings.TrimSpace(originalText)
		if len([]rune(alias)) <= 200 && alias != "" && !strings.ContainsAny(alias, "\n\r") {
			if _, err = tx.Exec(ctx, `INSERT INTO person_aliases (id,user_id,person_id,alias)
				SELECT $1,$2,p.id,$4 FROM persons p WHERE p.id=$3
				AND lower($4) NOT IN (lower(trim(p.first_name || ' ' || p.last_name)),lower(p.first_name),lower(p.last_name))
				ON CONFLICT DO NOTHING`, uuid.New(), userID, *input.PersonID, alias); err != nil {
				return SuggestionReviewResult{}, diagnostics.At(err)
			}
		}
		result.State = "accepted"
		if err := tx.Commit(ctx); err != nil {
			return SuggestionReviewResult{}, diagnostics.At(err)
		}
		return result, nil
	}
	if suggestionType == "person" && input.Action != "reject" {
		return SuggestionReviewResult{}, ErrInvalidSuggestion
	}
	if source == "user" && (!matchesSuggestionContent(currentContent, contentOffset, originalText) || len([]rune(originalText)) != contentLength) {
		return SuggestionReviewResult{}, ErrInvalidState
	}

	replacement := suggestedText
	if input.Action == "accept" {
		replacement, err = selectedSuggestionOption(optionJSON, suggestedText, input.OptionText)
		if err != nil {
			return SuggestionReviewResult{}, err
		}
	}
	modificationKind := "accepted_suggestion"
	if input.Action == "change" {
		replacement = input.ReplacementText
		modificationKind = "custom_replacement"
		result.State = "rejected"
	} else {
		result.State = "accepted"
	}
	if _, err = tx.Exec(ctx, `UPDATE document_suggestions SET state=$2::document_suggestion_state,reviewed_by=$3,reviewed_at=now() WHERE id=$1`, suggestionID, result.State, userID); err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	updated, applyErr := applyTextReplacement(ctx, tx, documentID, normalizationVersionID, spanID, userID,
		&suggestionID, modificationKind, currentContent, contentOffset, contentLength, replacement)
	if applyErr != nil {
		return SuggestionReviewResult{}, applyErr
	}
	result.Content = updated.Content
	result.ContentChanged = updated.ContentChanged
	result.SegmentationJob = updated.SegmentationJob
	if err := tx.Commit(ctx); err != nil {
		return SuggestionReviewResult{}, diagnostics.At(err)
	}
	return result, nil
}

func applyTextReplacement(ctx context.Context, tx pgx.Tx, documentID, versionID, spanID, userID uuid.UUID,
	suggestionID *uuid.UUID, action, currentContent string, offset, length int, replacement string) (TextUpdateResult, error) {
	updatedContent, oldContent, err := replaceSuggestionContent(currentContent, offset, length, replacement)
	if err != nil {
		return TextUpdateResult{}, err
	}
	if len([]rune(updatedContent)) > 2000 {
		var recovered bool
		if err = tx.QueryRow(ctx, `SELECT recovered_line_id IS NOT NULL FROM document_spans WHERE id=$1`, spanID).Scan(&recovered); err != nil {
			return TextUpdateResult{}, diagnostics.At(err)
		}
		if recovered {
			return TextUpdateResult{}, ErrInvalidLine
		}
	}
	result := TextUpdateResult{Content: updatedContent, ContentChanged: updatedContent != currentContent}
	if _, err = tx.Exec(ctx, `INSERT INTO document_span_modifications (id,document_id,normalization_version_id,span_id,source_suggestion_id,created_by,action,content_offset,content_length,original_content,replacement_content) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, uuid.New(), documentID, versionID, spanID, suggestionID, userID, action, offset, length, oldContent, replacement); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if !result.ContentChanged {
		return result, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE span_normalizations SET reviewed_content=$3,updated_at=now() WHERE normalization_version_id=$1 AND span_id=$2`, versionID, spanID, updatedContent); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE document_spans SET normalized_content=$2,updated_at=now() WHERE id=$1`, spanID, updatedContent); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	// A recovered line is user-owned source text. Preserve later edits across a
	// machine retry rather than restoring the originally confirmed draft.
	if _, err = tx.Exec(ctx, `UPDATE document_recovered_lines r SET content=$2
		FROM document_spans s WHERE s.id=$1 AND s.recovered_line_id=r.id`, spanID, updatedContent); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE document_spans SET content=$2,original_transcription=$2
		WHERE id=$1 AND recovered_line_id IS NOT NULL`, spanID, updatedContent); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	ranges, err := listSuggestionRanges(ctx, tx, versionID, spanID)
	if err != nil {
		return TextUpdateResult{}, err
	}
	for _, suggestionRange := range ranges {
		newOffset, newLength := rebaseSuggestionRange(suggestionRange.offset, suggestionRange.length, offset, length, len([]rune(replacement)))
		if _, err = tx.Exec(ctx, `UPDATE document_suggestions SET content_offset=$2,content_length=$3 WHERE id=$1`, suggestionRange.id, newOffset, newLength); err != nil {
			return TextUpdateResult{}, diagnostics.At(err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='stale',updated_at=now() WHERE normalization_version_id=$1 AND status IN ('processing','succeeded')`, versionID); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if err = cancelActiveSegmentationJobs(ctx, tx, documentID); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET segmentation_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	queued, err := createFollowingJob(ctx, tx, documentID, "segmentation")
	if err != nil {
		return TextUpdateResult{}, err
	}
	result.SegmentationJob = &queued
	return result, nil
}

func (s *PostgresStore) UpdateSpanText(ctx context.Context, userID, documentID uuid.UUID, input TextUpdateInput) (TextUpdateResult, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var normalizationState string
	err = tx.QueryRow(ctx, `SELECT normalization_processing_state FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&normalizationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return TextUpdateResult{}, ErrNotFound
	}
	if err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	var permission string
	err = tx.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2 FOR SHARE`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return TextUpdateResult{}, ErrNotFound
	}
	if err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return TextUpdateResult{}, ErrForbidden
	}
	if normalizationState == "queued" || normalizationState == "processing" {
		return TextUpdateResult{}, ErrProposalConflict
	}

	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT version.id FROM normalization_versions version
		JOIN transcription_versions transcription ON transcription.id=version.transcription_version_id
		WHERE version.id=$1 AND version.document_id=$2 AND version.status='succeeded'
			AND transcription.method='paddleocr'
			AND version.id=(SELECT id FROM normalization_versions WHERE document_id=$2 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		FOR UPDATE OF version`, input.NormalizationVersionID, documentID).Scan(&versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TextUpdateResult{}, ErrProposalConflict
	}
	if err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	var currentContent string
	err = tx.QueryRow(ctx, `SELECT COALESCE(sn.reviewed_content,sn.normalized_content)
		FROM span_normalizations sn JOIN document_spans span ON span.id=sn.span_id
		JOIN normalization_versions version ON version.id=sn.normalization_version_id
		WHERE sn.normalization_version_id=$1 AND sn.span_id=$2 AND span.transcription_version_id=version.transcription_version_id
		FOR UPDATE OF sn`, versionID, input.SpanID).Scan(&currentContent)
	if errors.Is(err, pgx.ErrNoRows) {
		return TextUpdateResult{}, ErrProposalConflict
	}
	if err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	if !matchesSuggestionContent(currentContent, input.ContentOffset, input.OriginalText) {
		return TextUpdateResult{}, ErrProposalConflict
	}
	result, err := applyTextReplacement(ctx, tx, documentID, versionID, input.SpanID, userID, nil,
		"custom_replacement", currentContent, input.ContentOffset, len([]rune(input.OriginalText)), input.ReplacementText)
	if err != nil {
		return TextUpdateResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TextUpdateResult{}, diagnostics.At(err)
	}
	return result, nil
}

func (s *PostgresStore) ProposeSuggestion(ctx context.Context, userID, documentID uuid.UUID, input SuggestionProposalInput) (SuggestionProposalResult, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var normalizationState string
	err = tx.QueryRow(ctx, `SELECT normalization_processing_state FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&normalizationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionProposalResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	var permission string
	err = tx.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2 FOR SHARE`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionProposalResult{}, ErrNotFound
	}
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	if !canProposeSuggestion(permission) || (input.PersonID != nil && !canReviewSuggestion(permission)) {
		return SuggestionProposalResult{}, ErrForbidden
	}
	if normalizationState == "queued" || normalizationState == "processing" {
		return SuggestionProposalResult{}, ErrProposalConflict
	}

	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT id FROM normalization_versions
		WHERE id=$1 AND document_id=$2 AND status='succeeded'
			AND id=(SELECT id FROM normalization_versions WHERE document_id=$2 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		FOR UPDATE`, input.NormalizationVersionID, documentID).Scan(&versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionProposalResult{}, ErrProposalConflict
	}
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	var content string
	err = tx.QueryRow(ctx, `SELECT COALESCE(sn.reviewed_content,sn.normalized_content)
		FROM span_normalizations sn JOIN document_spans span ON span.id=sn.span_id
		JOIN normalization_versions version ON version.id=sn.normalization_version_id
		WHERE sn.normalization_version_id=$1 AND sn.span_id=$2 AND span.transcription_version_id=version.transcription_version_id
		FOR UPDATE OF sn`, versionID, input.SpanID).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return SuggestionProposalResult{}, ErrProposalConflict
	}
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	originalRunes := []rune(input.OriginalText)
	if !matchesSuggestionContent(content, input.ContentOffset, input.OriginalText) {
		return SuggestionProposalResult{}, ErrProposalConflict
	}

	if input.PersonID != nil {
		var visible bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2)`, *input.PersonID, userID).Scan(&visible); err != nil {
			return SuggestionProposalResult{}, diagnostics.At(err)
		}
		if !visible {
			return SuggestionProposalResult{}, ErrNotFound
		}
		var overlaps bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM document_suggestions WHERE normalization_version_id=$1 AND span_id=$2
			AND suggestion_type='person' AND state='accepted' AND content_offset < $3 AND content_offset + content_length > $4)`,
			versionID, input.SpanID, input.ContentOffset+len(originalRunes), input.ContentOffset).Scan(&overlaps); err != nil {
			return SuggestionProposalResult{}, diagnostics.At(err)
		}
		if overlaps {
			return SuggestionProposalResult{}, ErrProposalConflict
		}
		result := SuggestionProposalResult{ID: uuid.New(), State: "accepted"}
		_, err = tx.Exec(ctx, `INSERT INTO document_suggestions
			(id,document_id,normalization_version_id,span_id,suggestion_type,content_offset,content_length,original_text,suggested_text,source,created_by,state,person_id,reviewed_by,reviewed_at)
			VALUES ($1,$2,$3,$4,'person',$5,$6,$7,$7,'user',$8,'accepted',$9,$8,now())`,
			result.ID, documentID, versionID, input.SpanID, input.ContentOffset, len(originalRunes), input.OriginalText, userID, *input.PersonID)
		if err != nil {
			return SuggestionProposalResult{}, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO persons_documents (person_id,document_id,role) VALUES ($1,$2,'mention') ON CONFLICT (person_id,document_id) DO NOTHING`, *input.PersonID, documentID); err != nil {
			return SuggestionProposalResult{}, diagnostics.At(err)
		}
		alias := strings.TrimSpace(input.OriginalText)
		if _, err = tx.Exec(ctx, `INSERT INTO person_aliases (id,user_id,person_id,alias)
			SELECT $1,$2,p.id,$4 FROM persons p WHERE p.id=$3
			AND lower($4) NOT IN (lower(trim(p.first_name || ' ' || p.last_name)),lower(p.first_name),lower(p.last_name))
			ON CONFLICT DO NOTHING`, uuid.New(), userID, *input.PersonID, alias); err != nil {
			return SuggestionProposalResult{}, diagnostics.At(err)
		}
		return result, diagnostics.At(tx.Commit(ctx))
	}
	result := SuggestionProposalResult{ID: uuid.New(), State: "proposed"}
	_, err = tx.Exec(ctx, `INSERT INTO document_suggestions
		(id,document_id,normalization_version_id,span_id,suggestion_type,content_offset,content_length,original_text,suggested_text,source,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'user',$10)`, result.ID, documentID, versionID, input.SpanID, input.Type,
		input.ContentOffset, len(originalRunes), input.OriginalText, input.SuggestedText, userID)
	if err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return SuggestionProposalResult{}, diagnostics.At(err)
	}
	return result, nil
}

func matchesSuggestionContent(content string, offset int, original string) bool {
	contentRunes := []rune(content)
	originalRunes := []rune(original)
	return offset >= 0 && offset <= len(contentRunes) && len(originalRunes) <= len(contentRunes)-offset &&
		string(contentRunes[offset:offset+len(originalRunes)]) == original
}

type suggestionRange struct {
	id     uuid.UUID
	offset int
	length int
}

func listSuggestionRanges(ctx context.Context, tx pgx.Tx, normalizationVersionID, spanID uuid.UUID) ([]suggestionRange, error) {
	rows, err := tx.Query(ctx, `SELECT id,COALESCE(content_offset,-1),COALESCE(content_length,-1) FROM document_suggestions WHERE normalization_version_id=$1 AND span_id=$2`, normalizationVersionID, spanID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	ranges := []suggestionRange{}
	for rows.Next() {
		var item suggestionRange
		if err := rows.Scan(&item.id, &item.offset, &item.length); err != nil {
			return nil, diagnostics.At(err)
		}
		if item.offset < 0 || item.length < 0 {
			continue
		}
		ranges = append(ranges, item)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	return ranges, nil
}

func rebaseSuggestionRange(offset, length, editOffset, removedLength, insertedLength int) (int, int) {
	editEnd := editOffset + removedLength
	suggestionEnd := offset + length
	delta := insertedLength - removedLength
	if suggestionEnd <= editOffset {
		return offset, length
	}
	if offset >= editEnd && (removedLength > 0 || offset > editOffset) {
		return offset + delta, length
	}
	left := 0
	if offset < editOffset {
		left = editOffset - offset
	}
	right := 0
	if suggestionEnd > editEnd {
		right = suggestionEnd - editEnd
	}
	newOffset := editOffset
	if offset < editOffset {
		newOffset = offset
	}
	return newOffset, left + insertedLength + right
}

func replaceSuggestionContent(content string, offset, length int, replacement string) (string, string, error) {
	contentRunes := []rune(content)
	if offset < 0 || length < 0 || offset > len(contentRunes) || length > len(contentRunes)-offset {
		return "", "", ErrInvalidState
	}
	end := offset + length
	updatedRunes := make([]rune, 0, len(contentRunes)-length+len([]rune(replacement)))
	updatedRunes = append(updatedRunes, contentRunes[:offset]...)
	updatedRunes = append(updatedRunes, []rune(replacement)...)
	updatedRunes = append(updatedRunes, contentRunes[end:]...)
	return string(updatedRunes), string(contentRunes[offset:end]), nil
}

func cancelActiveSegmentationJobs(ctx context.Context, tx pgx.Tx, documentID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE job_attempts a SET state='cancelled',completed_at=now() FROM jobs j WHERE a.job_id=j.id AND j.document_id=$1 AND j.job_type='classification' AND j.state IN ('queued','dispatching','accepted','running') AND j.current_attempt_id=a.id`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET state='cancelled',updated_at=now() WHERE document_id=$1 AND job_type='classification' AND state IN ('queued','dispatching','accepted','running')`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE classification_runs SET status='failed',updated_at=now() WHERE document_id=$1 AND status='processing'`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE documents SET classification_processing_state='not_started',embedding_processing_state='not_started',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE job_attempts a SET state='cancelled',completed_at=now() FROM jobs j WHERE a.job_id=j.id AND j.document_id=$1 AND j.job_type='embedding' AND j.state IN ('queued','dispatching','accepted','running') AND j.current_attempt_id=a.id`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET state='cancelled',updated_at=now() WHERE document_id=$1 AND job_type='embedding' AND state IN ('queued','dispatching','accepted','running')`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE embedding_runs SET status='failed',updated_at=now() WHERE document_id=$1 AND status='processing'`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE segment_embeddings e SET is_current=false FROM embedding_runs run WHERE run.id=e.embedding_run_id AND run.document_id=$1 AND e.is_current`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE job_attempts attempt SET state='cancelled',completed_at=now()
		FROM jobs job
		WHERE job.id=attempt.job_id AND job.document_id=$1 AND job.job_type='segmentation'
			AND job.state IN ('queued','dispatching','accepted','running')
			AND attempt.id=job.current_attempt_id`, documentID); err != nil {
		return diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET state='cancelled',updated_at=now() WHERE document_id=$1 AND job_type='segmentation' AND state IN ('queued','dispatching','accepted','running')`, documentID); err != nil {
		return diagnostics.At(err)
	}
	_, err := tx.Exec(ctx, `UPDATE segmentation_runs SET status='stale',updated_at=now() WHERE document_id=$1 AND status='processing'`, documentID)
	return diagnostics.At(err)
}

func allowsSuggestionForSource(sourceMethod, suggestionType string) bool {
	return (sourceMethod != "tika" && sourceMethod != "pdfium") || suggestionType != "transcription_correction"
}

func (s *PostgresStore) CompleteNormalization(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var lockedDocumentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	var versionID uuid.UUID
	var jobState string
	err = tx.QueryRow(ctx, `SELECT n.id,j.state FROM normalization_versions n JOIN jobs j ON j.id=n.job_id WHERE n.job_id=$1 AND n.attempt_id=$2 AND n.document_id=$3 AND j.current_attempt_id=$2 AND j.state IN ('accepted','running','succeeded') AND (SELECT count(*) FROM span_normalizations WHERE normalization_version_id=n.id)=n.expected_span_count FOR UPDATE OF n,j`, jobID, attemptID, documentID).Scan(&versionID, &jobState)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrInvalidArtifact
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if jobState == "succeeded" {
		var queued QueuedJob
		err = tx.QueryRow(ctx, `SELECT id,current_attempt_id,document_id,job_type,state FROM jobs WHERE document_id=$1 AND job_type='segmentation' ORDER BY created_at DESC LIMIT 1`, documentID).Scan(&queued.JobID, &queued.AttemptID, &queued.DocumentID, &queued.JobType, &queued.State)
		if errors.Is(err, pgx.ErrNoRows) {
			return QueuedJob{}, ErrInvalidState
		}
		if err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
		if err := tx.Commit(ctx); err != nil {
			return QueuedJob{}, diagnostics.At(err)
		}
		return queued, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE normalization_versions SET status='succeeded',updated_at=now() WHERE id=$1`, versionID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE document_spans s SET normalized_content=COALESCE(sn.reviewed_content,sn.normalized_content),updated_at=now() FROM span_normalizations sn WHERE sn.normalization_version_id=$1 AND s.id=sn.span_id`, versionID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err = cancelActiveSegmentationJobs(ctx, tx, documentID); err != nil {
		return QueuedJob{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE job_attempts SET state='succeeded',completed_at=now() WHERE id=$1`, attemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1`, jobID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET normalization_processing_state='succeeded',segmentation_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	queued, err := createFollowingJob(ctx, tx, documentID, "segmentation")
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}

func (s *PostgresStore) RecordSegmentation(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input SegmentationInput) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var normalizationVersionID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT n.id FROM jobs j JOIN normalization_versions n ON n.document_id=j.document_id AND n.status='succeeded' WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.document_id=$3 AND j.job_type='segmentation' AND j.state IN ('accepted','running') ORDER BY n.updated_at DESC LIMIT 1 FOR UPDATE OF n,j`, jobID, attemptID, documentID).Scan(&normalizationVersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleAttempt
	}
	if err != nil {
		return diagnostics.At(err)
	}
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO segmentation_runs (id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'processing') ON CONFLICT (attempt_id) DO UPDATE SET configuration_version=EXCLUDED.configuration_version,target_token_count=EXCLUDED.target_token_count,overlap_token_count=EXCLUDED.overlap_token_count,expected_segment_count=EXCLUDED.expected_segment_count,status='processing',updated_at=now() RETURNING id`, uuid.New(), documentID, normalizationVersionID, jobID, attemptID, input.ConfigurationVersion, input.TargetTokenCount, input.OverlapTokenCount, input.TotalSegments).Scan(&runID)
	if err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM document_segments WHERE segmentation_run_id=$1 AND ordinal >= $2`, runID, input.TotalSegments); err != nil {
		return diagnostics.At(err)
	}
	for _, segment := range input.Segments {
		var ordered bool
		err = tx.QueryRow(ctx, `
			SELECT (f.reading_order,f.ordinal) <= (l.reading_order,l.ordinal)
			FROM normalization_versions n
			JOIN document_spans f ON f.id=$1 AND f.transcription_version_id=n.transcription_version_id
			JOIN document_spans l ON l.id=$2 AND l.transcription_version_id=n.transcription_version_id
			LEFT JOIN span_normalizations fn ON fn.span_id=f.id AND fn.normalization_version_id=n.id
			LEFT JOIN span_normalizations ln ON ln.span_id=l.id AND ln.normalization_version_id=n.id
			WHERE n.id=$3 AND (fn.span_id IS NOT NULL OR f.recovered_line_id IS NOT NULL)
				AND (ln.span_id IS NOT NULL OR l.recovered_line_id IS NOT NULL)`,
			segment.FirstSpanID, segment.LastSpanID, normalizationVersionID).Scan(&ordered)
		if errors.Is(err, pgx.ErrNoRows) || !ordered {
			return ErrInvalidArtifact
		}
		if err != nil {
			return diagnostics.At(err)
		}
		var expectedContent string
		err = tx.QueryRow(ctx, `
			SELECT string_agg(COALESCE(sn.reviewed_content,sn.normalized_content,s.content),E'\n' ORDER BY s.reading_order,s.ordinal)
			FROM normalization_versions n
			JOIN document_spans s ON s.transcription_version_id=n.transcription_version_id
			LEFT JOIN span_normalizations sn ON sn.normalization_version_id=n.id AND sn.span_id=s.id
			JOIN document_spans first_span ON first_span.id=$2
			JOIN document_spans last_span ON last_span.id=$3
			WHERE n.id=$1 AND (sn.span_id IS NOT NULL OR s.recovered_line_id IS NOT NULL)
				AND (s.reading_order,s.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal)
					AND (last_span.reading_order,last_span.ordinal)`, normalizationVersionID, segment.FirstSpanID, segment.LastSpanID).Scan(&expectedContent)
		if err != nil {
			return diagnostics.At(err)
		}
		if segment.Content != expectedContent {
			return ErrInvalidArtifact
		}
		_, err = tx.Exec(ctx, `INSERT INTO document_segments (id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (segmentation_run_id,ordinal) DO UPDATE SET first_span_id=EXCLUDED.first_span_id,last_span_id=EXCLUDED.last_span_id,content=EXCLUDED.content,estimated_token_count=EXCLUDED.estimated_token_count`, uuid.New(), runID, segment.Ordinal, segment.FirstSpanID, segment.LastSpanID, segment.Content, segment.EstimatedTokenCount)
		if err != nil {
			return diagnostics.At(err)
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) CompleteSegmentation(ctx context.Context, documentID, jobID, attemptID uuid.UUID) ([]QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var lockedDocumentID, normalizationVersionID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, diagnostics.At(err)
	}
	if err = tx.QueryRow(ctx, `SELECT normalization_version_id FROM segmentation_runs WHERE job_id=$1 AND attempt_id=$2 AND document_id=$3`, jobID, attemptID, documentID).Scan(&normalizationVersionID); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidArtifact
	} else if err != nil {
		return nil, diagnostics.At(err)
	}
	if err = tx.QueryRow(ctx, `SELECT id FROM normalization_versions WHERE id=$1 FOR UPDATE`, normalizationVersionID).Scan(&normalizationVersionID); err != nil {
		return nil, diagnostics.At(err)
	}
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT r.id FROM segmentation_runs r JOIN jobs j ON j.id=r.job_id WHERE r.job_id=$1 AND r.attempt_id=$2 AND r.document_id=$3 AND j.current_attempt_id=$2 AND j.state IN ('accepted','running','succeeded') AND EXISTS (SELECT 1 FROM document_segments s WHERE s.segmentation_run_id=r.id HAVING count(*)=r.expected_segment_count AND min(s.ordinal)=0 AND max(s.ordinal)=r.expected_segment_count-1) FOR UPDATE OF r,j`, jobID, attemptID, documentID).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidArtifact
	}
	if err != nil {
		return nil, diagnostics.At(err)
	}
	var currentState string
	if err = tx.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1 AND current_attempt_id=$2 FOR UPDATE`, jobID, attemptID).Scan(&currentState); err != nil {
		return nil, diagnostics.At(err)
	}
	if currentState == "succeeded" {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ON (job_type) id,current_attempt_id,document_id,job_type,state FROM jobs WHERE document_id=$1 AND job_type IN ('classification','embedding') ORDER BY job_type,created_at DESC`, documentID)
		if err != nil {
			return nil, diagnostics.At(err)
		}
		defer rows.Close()
		queued := []QueuedJob{}
		seen := map[string]bool{}
		for rows.Next() {
			var item QueuedJob
			if err := rows.Scan(&item.JobID, &item.AttemptID, &item.DocumentID, &item.JobType, &item.State); err != nil {
				return nil, diagnostics.At(err)
			}
			if !seen[item.JobType] {
				queued = append(queued, item)
				seen[item.JobType] = true
			}
		}
		if err := rows.Err(); err != nil {
			return nil, diagnostics.At(err)
		}
		rows.Close()
		if len(queued) != 2 {
			return nil, ErrInvalidState
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, diagnostics.At(err)
		}
		return queued, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='succeeded',updated_at=now() WHERE id=$1`, runID); err != nil {
		return nil, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE job_attempts SET state='succeeded',completed_at=now() WHERE id=$1`, attemptID); err != nil {
		return nil, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1`, jobID); err != nil {
		return nil, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET segmentation_processing_state='succeeded',classification_processing_state='queued',embedding_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return nil, diagnostics.At(err)
	}
	classificationJob, err := createFollowingJob(ctx, tx, documentID, "classification")
	if err != nil {
		return nil, diagnostics.At(err)
	}
	embeddingJob, err := createFollowingJob(ctx, tx, documentID, "embedding")
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, diagnostics.At(err)
	}
	return []QueuedJob{classificationJob, embeddingJob}, nil
}

// markRetryQueued keeps document-level processing state consistent for bounded
// retries and explicit restarts. Call with the document row locked by the caller.
func markRetryQueued(ctx context.Context, tx pgx.Tx, documentID uuid.UUID, jobType string) error {
	_, err := tx.Exec(ctx, `
		UPDATE documents SET
			artifact_processing_state=CASE WHEN $2='artifacts' THEN 'queued' ELSE artifact_processing_state END,
			transcription_processing_state=CASE WHEN $2='transcription' THEN 'queued' ELSE transcription_processing_state END,
			normalization_processing_state=CASE WHEN $2='normalization' THEN 'queued' ELSE normalization_processing_state END,
			segmentation_processing_state=CASE WHEN $2='segmentation' THEN 'queued' ELSE segmentation_processing_state END,
			classification_processing_state=CASE WHEN $2='classification' THEN 'queued' ELSE classification_processing_state END,
			embedding_processing_state=CASE WHEN $2='embedding' THEN 'queued' ELSE embedding_processing_state END,
			updated_at=now()
		WHERE id=$1`, documentID, jobType)
	return diagnostics.At(err)
}

func (s *PostgresStore) RetryFailed(ctx context.Context, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	return s.requeueFailed(ctx, jobID, attemptID, true)
}

func (s *PostgresStore) RestartFailed(ctx context.Context, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	return s.requeueFailed(ctx, jobID, attemptID, false)
}

// requeueFailed locks the document before the job to match other processing
// transitions. A bounded retry reports exhaustion without modifying history;
// an explicit restart continues numbering attempts on the same durable job.
func (s *PostgresStore) requeueFailed(ctx context.Context, jobID, attemptID uuid.UUID, bounded bool) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var candidateDocumentID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT document_id FROM jobs WHERE id=$1 AND current_attempt_id=$2 AND state IN ('failed','timed_out')`, jobID, attemptID).Scan(&candidateDocumentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	var lockedDocumentID uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, candidateDocumentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	} else if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}

	var documentID uuid.UUID
	var jobType string
	var attemptNumber int
	err = tx.QueryRow(ctx, `
		SELECT j.document_id,j.job_type,a.attempt_number FROM jobs j
		JOIN job_attempts a ON a.id=j.current_attempt_id
		WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.state IN ('failed','timed_out')
		FOR UPDATE OF j,a`, jobID, attemptID).Scan(&documentID, &jobType, &attemptNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if bounded && attemptNumber >= 5 {
		return QueuedJob{}, ErrRetryExhausted
	}

	queued := QueuedJob{JobID: jobID, AttemptID: uuid.New(), DocumentID: documentID, JobType: jobType}
	if _, err = tx.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,$3,'queued')`, queued.AttemptID, queued.JobID, attemptNumber+1); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='queued',current_attempt_id=$2,updated_at=now() WHERE id=$1`, queued.JobID, queued.AttemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err = markRetryQueued(ctx, tx, documentID, jobType); err != nil {
		return QueuedJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}

func (s *PostgresStore) ExpireTimedOut(ctx context.Context) ([]QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	candidateRows, err := tx.Query(ctx, `
		SELECT DISTINCT j.document_id
		FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id
		WHERE j.state IN ('accepted','running') AND a.heartbeat_expires_at IS NOT NULL
			AND a.heartbeat_expires_at < now()
		ORDER BY j.document_id`)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	documentIDs := []uuid.UUID{}
	for candidateRows.Next() {
		var documentID uuid.UUID
		if err := candidateRows.Scan(&documentID); err != nil {
			candidateRows.Close()
			return nil, diagnostics.At(err)
		}
		documentIDs = append(documentIDs, documentID)
	}
	if err := candidateRows.Err(); err != nil {
		candidateRows.Close()
		return nil, diagnostics.At(err)
	}
	candidateRows.Close()
	for _, documentID := range documentIDs {
		var lockedDocumentID uuid.UUID
		if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, diagnostics.At(err)
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT j.id, j.document_id, j.job_type, a.id, a.attempt_number
		FROM jobs j
		JOIN job_attempts a ON a.id = j.current_attempt_id
		WHERE j.state IN ('accepted','running')
		  AND a.heartbeat_expires_at IS NOT NULL
		  AND a.heartbeat_expires_at < now()
		ORDER BY a.heartbeat_expires_at
		FOR UPDATE OF j, a SKIP LOCKED`)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	type expiredAttempt struct {
		jobID, documentID, attemptID uuid.UUID
		jobType                      string
		attemptNumber                int
	}
	expired := []expiredAttempt{}
	for rows.Next() {
		var item expiredAttempt
		if err := rows.Scan(&item.jobID, &item.documentID, &item.jobType, &item.attemptID, &item.attemptNumber); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		expired = append(expired, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, diagnostics.At(err)
	}
	rows.Close()

	queued := make([]QueuedJob, 0, len(expired))
	for _, item := range expired {
		if _, err = tx.Exec(ctx, `
			UPDATE job_attempts SET state = 'timed_out', completed_at = now(), retryable = true,
				error_code = 'heartbeat_expired', error_message = 'Worker heartbeat expired.'
			WHERE id = $1`, item.attemptID); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `
			UPDATE transcription_versions SET status = 'failed', updated_at = now()
			WHERE attempt_id = $1`, item.attemptID); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE normalization_versions SET status='failed', updated_at=now() WHERE attempt_id=$1`, item.attemptID); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='failed', updated_at=now() WHERE attempt_id=$1`, item.attemptID); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE embedding_runs SET status='failed', updated_at=now() WHERE attempt_id=$1`, item.attemptID); err != nil {
			return nil, diagnostics.At(err)
		}

		if item.attemptNumber >= 5 {
			if _, err = tx.Exec(ctx, `UPDATE jobs SET state = 'timed_out', updated_at = now() WHERE id = $1`, item.jobID); err != nil {
				return nil, diagnostics.At(err)
			}
			if _, err = tx.Exec(ctx, `
				UPDATE documents SET
					artifact_processing_state = CASE WHEN $2 = 'artifacts' THEN 'failed' ELSE artifact_processing_state END,
					transcription_processing_state = CASE WHEN $2 = 'transcription' THEN 'failed' ELSE transcription_processing_state END,
					normalization_processing_state = CASE WHEN $2 = 'normalization' THEN 'failed' ELSE normalization_processing_state END,
					segmentation_processing_state = CASE WHEN $2 = 'segmentation' THEN 'failed' ELSE segmentation_processing_state END,
					classification_processing_state = CASE WHEN $2 = 'classification' THEN 'failed' ELSE classification_processing_state END,
					embedding_processing_state = CASE WHEN $2 = 'embedding' THEN 'failed' ELSE embedding_processing_state END,
					updated_at = now()
				WHERE id = $1`, item.documentID, item.jobType); err != nil {
				return nil, diagnostics.At(err)
			}
			continue
		}

		newAttemptID := uuid.New()
		if _, err = tx.Exec(ctx, `
			INSERT INTO job_attempts (id, job_id, attempt_number, state)
			VALUES ($1, $2, $3, 'queued')`, newAttemptID, item.jobID, item.attemptNumber+1); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `
			UPDATE jobs SET state = 'queued', current_attempt_id = $2, updated_at = now()
			WHERE id = $1`, item.jobID, newAttemptID); err != nil {
			return nil, diagnostics.At(err)
		}
		if _, err = tx.Exec(ctx, `
			UPDATE documents SET
				artifact_processing_state = CASE WHEN $2 = 'artifacts' THEN 'queued' ELSE artifact_processing_state END,
				transcription_processing_state = CASE WHEN $2 = 'transcription' THEN 'queued' ELSE transcription_processing_state END,
				normalization_processing_state = CASE WHEN $2 = 'normalization' THEN 'queued' ELSE normalization_processing_state END,
				segmentation_processing_state = CASE WHEN $2 = 'segmentation' THEN 'queued' ELSE segmentation_processing_state END,
				classification_processing_state = CASE WHEN $2 = 'classification' THEN 'queued' ELSE classification_processing_state END,
				embedding_processing_state = CASE WHEN $2 = 'embedding' THEN 'queued' ELSE embedding_processing_state END,
				updated_at = now()
			WHERE id = $1`, item.documentID, item.jobType); err != nil {
			return nil, diagnostics.At(err)
		}
		queued = append(queued, QueuedJob{
			JobID: item.jobID, AttemptID: newAttemptID, DocumentID: item.documentID, JobType: item.jobType,
		})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, diagnostics.At(err)
	}
	return queued, nil
}

func (s *PostgresStore) PendingJobs(ctx context.Context) ([]QueuedJob, error) {
	rows, err := s.db.Query(ctx, `
		SELECT j.id, j.current_attempt_id, j.document_id, j.job_type
		FROM jobs j
		JOIN job_attempts a ON a.id = j.current_attempt_id
		WHERE j.state = 'queued' AND a.state = 'queued'
		ORDER BY j.created_at`)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []QueuedJob{}
	for rows.Next() {
		var job QueuedJob
		if err := rows.Scan(&job.JobID, &job.AttemptID, &job.DocumentID, &job.JobType); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, job)
	}
	return result, diagnostics.At(rows.Err())
}
