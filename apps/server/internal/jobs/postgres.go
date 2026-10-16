package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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
			(j.state='failed'),a.error_message,j.updated_at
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
	err := s.db.QueryRow(ctx, `SELECT a.id FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id WHERE j.id=$1 AND j.state='failed'`, jobID).Scan(&attemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return attemptID, diagnostics.At(err)
}

func (s *PostgresStore) RetryCandidates(ctx context.Context, jobType string) ([]QueuedJob, error) {
	rows, err := s.db.Query(ctx, `SELECT j.id,a.id,j.document_id,j.job_type FROM jobs j JOIN job_attempts a ON a.id=j.current_attempt_id WHERE ($1='all' OR j.job_type=$1) AND j.state='failed' ORDER BY j.updated_at`, jobType)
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
	if jobType == "normalization" || jobType == "segmentation" {
		return documentID, jobType, state, []DispatchSource{}, nil
	}
	kind := "original"
	var artifactAttempt *uuid.UUID
	if jobType == "transcription" {
		if err := s.db.QueryRow(ctx, `SELECT current_attempt_id FROM jobs WHERE document_id=$1 AND job_type='artifacts' AND state='succeeded' ORDER BY updated_at DESC LIMIT 1`, documentID).Scan(&artifactAttempt); err != nil {
			return uuid.Nil, "", "", nil, ErrNotFound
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
				updated_at = now()
			FROM jobs j WHERE j.id = $1 AND d.id = j.document_id`, jobID)
	} else if update.State == "failed" {
		_, err = tx.Exec(ctx, `
			UPDATE documents d SET
				artifact_processing_state = CASE WHEN j.job_type = 'artifacts' THEN 'failed' ELSE d.artifact_processing_state END,
				transcription_processing_state = CASE WHEN j.job_type = 'transcription' THEN 'failed' ELSE d.transcription_processing_state END,
				normalization_processing_state = CASE WHEN j.job_type = 'normalization' THEN 'failed' ELSE d.normalization_processing_state END,
				segmentation_processing_state = CASE WHEN j.job_type = 'segmentation' THEN 'failed' ELSE d.segmentation_processing_state END,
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
		WHERE transcription_version_id = $1 AND ordinal >= $2`, versionID, input.TotalSpans); err != nil {
		return diagnostics.At(err)
	}

	for _, span := range input.Spans {
		geometry, err := json.Marshal(span.SourceGeometry)
		if err != nil {
			return diagnostics.At(fmt.Errorf("marshal span geometry: %w", err))
		}
		var spanID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO document_spans
				(id, transcription_version_id, ordinal, span_type, original_transcription, content, confidence, source_geometry)
			VALUES ($1,$2,$3,$4,$5,$5,$6,$7)
			ON CONFLICT (transcription_version_id, ordinal) DO UPDATE SET
				original_transcription = EXCLUDED.original_transcription,
				confidence = EXCLUDED.confidence,
				source_geometry = EXCLUDED.source_geometry,
				updated_at = now()
			RETURNING id`, uuid.New(), versionID, span.Ordinal, span.SpanType,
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

	var state string
	err = tx.QueryRow(ctx, `
		SELECT j.state FROM jobs j
		JOIN transcription_versions v ON v.job_id = j.id AND v.attempt_id = $2
		WHERE j.id = $1 AND j.current_attempt_id = $2 AND j.document_id = $3
		  AND j.job_type = 'transcription' AND v.expected_span_count IS NOT NULL AND EXISTS (
			SELECT 1 FROM document_spans s WHERE s.transcription_version_id = v.id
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
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: jobType}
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
		query = `SELECT v.id,v.method,s.id,s.ordinal,s.content FROM transcription_versions v JOIN document_spans s ON s.transcription_version_id=v.id WHERE v.document_id=$1 AND v.status='succeeded' AND v.id=(SELECT id FROM transcription_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) ORDER BY s.ordinal`
	case "segmentation":
		query = `SELECT n.id,v.method,s.id,s.ordinal,sn.normalized_content FROM normalization_versions n JOIN transcription_versions v ON v.id=n.transcription_version_id JOIN span_normalizations sn ON sn.normalization_version_id=n.id JOIN document_spans s ON s.id=sn.span_id WHERE n.document_id=$1 AND n.status='succeeded' AND n.id=(SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) ORDER BY s.ordinal`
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
		if err := rows.Scan(&versionID, &sourceMethod, &span.ID, &span.Ordinal, &span.Content); err != nil {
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
		if _, err = tx.Exec(ctx, `DELETE FROM document_suggestions WHERE normalization_version_id=$1 AND span_id=$2 AND state='proposed'`, versionID, span.SpanID); err != nil {
			return diagnostics.At(err)
		}
		sourceRunes := []rune(source)
		for _, suggestion := range span.Suggestions {
			if !allowsSuggestionForSource(sourceMethod, suggestion.Type) {
				return ErrInvalidArtifact
			}
			end := suggestion.SourceOffset + suggestion.SourceLength
			if end > len(sourceRunes) || string(sourceRunes[suggestion.SourceOffset:end]) != suggestion.OriginalText {
				return ErrInvalidArtifact
			}
			_, err = tx.Exec(ctx, `INSERT INTO document_suggestions (id,document_id,normalization_version_id,span_id,suggestion_type,source_offset,source_length,original_text,suggested_text,confidence) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, uuid.New(), documentID, versionID, span.SpanID, suggestion.Type, suggestion.SourceOffset, suggestion.SourceLength, suggestion.OriginalText, suggestion.SuggestedText, suggestion.Confidence)
			if err != nil {
				return diagnostics.At(err)
			}
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}

func allowsSuggestionForSource(sourceMethod, suggestionType string) bool {
	return sourceMethod != "tika" || suggestionType != "transcription_correction"
}

func (s *PostgresStore) CompleteNormalization(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT n.id FROM normalization_versions n JOIN jobs j ON j.id=n.job_id WHERE n.job_id=$1 AND n.attempt_id=$2 AND n.document_id=$3 AND j.current_attempt_id=$2 AND j.state IN ('accepted','running','succeeded') AND (SELECT count(*) FROM span_normalizations WHERE normalization_version_id=n.id)=n.expected_span_count FOR UPDATE OF n,j`, jobID, attemptID, documentID).Scan(&versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrInvalidArtifact
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE normalization_versions SET status='succeeded',updated_at=now() WHERE id=$1`, versionID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE document_spans s SET normalized_content=sn.normalized_content,updated_at=now() FROM span_normalizations sn WHERE sn.normalization_version_id=$1 AND s.id=sn.span_id`, versionID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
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
	err = tx.QueryRow(ctx, `SELECT n.id FROM jobs j JOIN normalization_versions n ON n.document_id=j.document_id AND n.status='succeeded' WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.document_id=$3 AND j.job_type='segmentation' AND j.state IN ('accepted','running') ORDER BY n.updated_at DESC LIMIT 1`, jobID, attemptID, documentID).Scan(&normalizationVersionID)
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
		var firstOrdinal, lastOrdinal int
		err = tx.QueryRow(ctx, `SELECT f.ordinal,l.ordinal FROM document_spans f JOIN span_normalizations fn ON fn.span_id=f.id AND fn.normalization_version_id=$3 JOIN document_spans l ON l.id=$2 JOIN span_normalizations ln ON ln.span_id=l.id AND ln.normalization_version_id=$3 WHERE f.id=$1`, segment.FirstSpanID, segment.LastSpanID, normalizationVersionID).Scan(&firstOrdinal, &lastOrdinal)
		if errors.Is(err, pgx.ErrNoRows) || firstOrdinal > lastOrdinal {
			return ErrInvalidArtifact
		}
		if err != nil {
			return diagnostics.At(err)
		}
		var expectedContent string
		err = tx.QueryRow(ctx, `SELECT string_agg(sn.normalized_content,E'\n' ORDER BY s.ordinal) FROM span_normalizations sn JOIN document_spans s ON s.id=sn.span_id WHERE sn.normalization_version_id=$1 AND s.ordinal BETWEEN $2 AND $3`, normalizationVersionID, firstOrdinal, lastOrdinal).Scan(&expectedContent)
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

func (s *PostgresStore) CompleteSegmentation(ctx context.Context, documentID, jobID, attemptID uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT r.id FROM segmentation_runs r JOIN jobs j ON j.id=r.job_id WHERE r.job_id=$1 AND r.attempt_id=$2 AND r.document_id=$3 AND j.current_attempt_id=$2 AND j.state IN ('accepted','running','succeeded') AND EXISTS (SELECT 1 FROM document_segments s WHERE s.segmentation_run_id=r.id HAVING count(*)=r.expected_segment_count AND min(s.ordinal)=0 AND max(s.ordinal)=r.expected_segment_count-1) FOR UPDATE OF r,j`, jobID, attemptID, documentID).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidArtifact
	}
	if err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='succeeded',updated_at=now() WHERE id=$1`, runID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE job_attempts SET state='succeeded',completed_at=now() WHERE id=$1`, attemptID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1`, jobID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET segmentation_processing_state='succeeded',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) RetryFailed(ctx context.Context, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var documentID uuid.UUID
	var jobType string
	var attemptNumber int
	err = tx.QueryRow(ctx, `
		SELECT j.document_id, j.job_type, a.attempt_number
		FROM jobs j JOIN job_attempts a ON a.id = j.current_attempt_id
		WHERE j.id = $1 AND j.current_attempt_id = $2 AND j.state = 'failed'
		FOR UPDATE`, jobID, attemptID).Scan(&documentID, &jobType, &attemptNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if attemptNumber >= 5 {
		return QueuedJob{}, ErrRetryExhausted
	}

	newAttemptID := uuid.New()
	if _, err = tx.Exec(ctx, `
		INSERT INTO job_attempts (id, job_id, attempt_number, state)
		VALUES ($1, $2, $3, 'queued')`, newAttemptID, jobID, attemptNumber+1); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		UPDATE jobs SET state = 'queued', current_attempt_id = $2, updated_at = now()
		WHERE id = $1`, jobID, newAttemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		UPDATE documents SET
			artifact_processing_state = CASE WHEN $2 = 'artifacts' THEN 'queued' ELSE artifact_processing_state END,
			transcription_processing_state = CASE WHEN $2 = 'transcription' THEN 'queued' ELSE transcription_processing_state END,
			normalization_processing_state = CASE WHEN $2 = 'normalization' THEN 'queued' ELSE normalization_processing_state END,
			segmentation_processing_state = CASE WHEN $2 = 'segmentation' THEN 'queued' ELSE segmentation_processing_state END,
			updated_at = now() WHERE id = $1`, documentID, jobType); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return QueuedJob{JobID: jobID, AttemptID: newAttemptID, DocumentID: documentID, JobType: jobType}, nil
}

func (s *PostgresStore) RestartFailed(ctx context.Context, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var documentID uuid.UUID
	var jobType string
	var attemptNumber int
	err = tx.QueryRow(ctx, `
		SELECT j.document_id,j.job_type,a.attempt_number FROM jobs j
		JOIN job_attempts a ON a.id=j.current_attempt_id
		WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.state='failed'
		FOR UPDATE OF j,a`, jobID, attemptID).Scan(&documentID, &jobType, &attemptNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrStaleAttempt
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}

	queued := QueuedJob{JobID: jobID, AttemptID: uuid.New(), DocumentID: documentID, JobType: jobType}
	if _, err = tx.Exec(ctx, `INSERT INTO job_attempts (id,job_id,attempt_number,state) VALUES ($1,$2,$3,'queued')`, queued.AttemptID, queued.JobID, attemptNumber+1); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='queued',current_attempt_id=$2,updated_at=now() WHERE id=$1`, queued.JobID, queued.AttemptID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `
		UPDATE documents SET
			artifact_processing_state=CASE WHEN $2='artifacts' THEN 'queued' ELSE artifact_processing_state END,
			transcription_processing_state=CASE WHEN $2='transcription' THEN 'queued' ELSE transcription_processing_state END,
			normalization_processing_state=CASE WHEN $2='normalization' THEN 'queued' ELSE normalization_processing_state END,
			segmentation_processing_state=CASE WHEN $2='segmentation' THEN 'queued' ELSE segmentation_processing_state END,
			updated_at=now()
		WHERE id=$1`, documentID, jobType); err != nil {
		return QueuedJob{}, diagnostics.At(err)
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
