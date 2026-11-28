package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func (s *PostgresStore) EmbeddingInput(ctx context.Context, jobID, attemptID uuid.UUID) (EmbeddingInput, error) {
	var input EmbeddingInput
	err := s.db.QueryRow(ctx, `
		SELECT j.document_id,run.id
		FROM jobs j
		JOIN segmentation_runs run ON run.document_id=j.document_id AND run.status='succeeded'
		WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.job_type='embedding'
			AND j.state IN ('queued','dispatching','accepted','running')
			AND run.id=(SELECT id FROM segmentation_runs WHERE document_id=j.document_id AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)`, jobID, attemptID).Scan(&input.DocumentID, &input.SegmentationRunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return EmbeddingInput{}, ErrStaleAttempt
	}
	if err != nil {
		return EmbeddingInput{}, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, `SELECT id,ordinal,content FROM document_segments WHERE segmentation_run_id=$1 ORDER BY ordinal`, input.SegmentationRunID)
	if err != nil {
		return EmbeddingInput{}, diagnostics.At(err)
	}
	defer rows.Close()
	input.Segments = []EmbeddingSegment{}
	for rows.Next() {
		var segment EmbeddingSegment
		if err := rows.Scan(&segment.ID, &segment.Ordinal, &segment.Content); err != nil {
			return EmbeddingInput{}, diagnostics.At(err)
		}
		input.Segments = append(input.Segments, segment)
	}
	return input, diagnostics.At(rows.Err())
}

func (s *PostgresStore) RecordEmbeddings(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input EmbeddingBatch) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var lockedDocumentID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return diagnostics.At(err)
	}
	var expected int
	err = tx.QueryRow(ctx, `
		SELECT run.expected_segment_count
		FROM jobs j JOIN segmentation_runs run ON run.id=$4 AND run.document_id=j.document_id AND run.status='succeeded'
		WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.document_id=$3 AND j.job_type='embedding'
			AND j.state IN ('accepted','running')
			AND run.id=(SELECT id FROM segmentation_runs WHERE document_id=$3 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		FOR UPDATE OF j,run`, jobID, attemptID, documentID, input.SegmentationRunID).Scan(&expected)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleAttempt
	}
	if err != nil {
		return diagnostics.At(err)
	}
	if expected != input.TotalSegments {
		return ErrInvalidArtifact
	}
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO embedding_runs
			(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,embedding_space_id,dimensions,metric,expected_segment_count,status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'processing')
		ON CONFLICT (attempt_id) DO UPDATE SET updated_at=now()
		WHERE embedding_runs.document_id=EXCLUDED.document_id
			AND embedding_runs.segmentation_run_id=EXCLUDED.segmentation_run_id
			AND embedding_runs.provider_type=EXCLUDED.provider_type
			AND embedding_runs.model=EXCLUDED.model
			AND embedding_runs.model_version=EXCLUDED.model_version
			AND embedding_runs.configuration_version=EXCLUDED.configuration_version
			AND embedding_runs.embedding_space_id=EXCLUDED.embedding_space_id
			AND embedding_runs.dimensions=EXCLUDED.dimensions
			AND embedding_runs.metric=EXCLUDED.metric
			AND embedding_runs.expected_segment_count=EXCLUDED.expected_segment_count
			AND embedding_runs.status='processing'
		RETURNING id`, uuid.New(), documentID, input.SegmentationRunID, jobID, attemptID, input.ProviderType, input.Model, input.ModelVersion, input.ConfigurationVersion, input.EmbeddingSpaceID, input.Dimensions, input.Metric, input.TotalSegments).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidState
	}
	if err != nil {
		return diagnostics.At(err)
	}
	for _, result := range input.Segments {
		var content string
		if err := tx.QueryRow(ctx, `SELECT content FROM document_segments WHERE id=$1 AND segmentation_run_id=$2`, result.SegmentID, input.SegmentationRunID).Scan(&content); errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidArtifact
		} else if err != nil {
			return diagnostics.At(err)
		}
		hash := sha256.Sum256([]byte(content))
		if hex.EncodeToString(hash[:]) != result.ContentSHA256 {
			return ErrInvalidArtifact
		}
		vector := pgVectorLiteral(result.Embedding)
		_, err = tx.Exec(ctx, `
			INSERT INTO segment_embeddings (id,embedding_run_id,segment_id,content_sha256,dimensions,embedding)
			VALUES ($1,$2,$3,$4,$5,$6::vector)
			ON CONFLICT (embedding_run_id,segment_id) DO UPDATE SET
				content_sha256=EXCLUDED.content_sha256,dimensions=EXCLUDED.dimensions,embedding=EXCLUDED.embedding`,
			uuid.New(), runID, result.SegmentID, result.ContentSHA256, input.Dimensions, vector)
		if err != nil {
			return diagnostics.At(err)
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}

func pgVectorLiteral(values []float64) string {
	var builder strings.Builder
	builder.Grow(len(values) * 8)
	builder.WriteByte('[')
	for index, value := range values {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(fmt.Sprintf("%.9g", value))
	}
	builder.WriteByte(']')
	return builder.String()
}

func (s *PostgresStore) CompleteEmbedding(ctx context.Context, documentID, jobID, attemptID uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var lockedDocumentID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&lockedDocumentID); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return diagnostics.At(err)
	}
	var runID uuid.UUID
	var expected int
	err = tx.QueryRow(ctx, `
		SELECT r.id,r.expected_segment_count
		FROM embedding_runs r JOIN jobs j ON j.id=r.job_id
		JOIN segmentation_runs segmentation ON segmentation.id=r.segmentation_run_id AND segmentation.status='succeeded'
		WHERE r.document_id=$1 AND r.job_id=$2 AND r.attempt_id=$3 AND j.current_attempt_id=$3
			AND j.job_type='embedding' AND j.state IN ('accepted','running','succeeded')
			AND segmentation.id=(SELECT id FROM segmentation_runs WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		FOR UPDATE OF r,j`, documentID, jobID, attemptID).Scan(&runID, &expected)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidState
	}
	if err != nil {
		return diagnostics.At(err)
	}
	var currentState string
	if err := tx.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1 AND current_attempt_id=$2 FOR UPDATE`, jobID, attemptID).Scan(&currentState); err != nil {
		return diagnostics.At(err)
	}
	var recorded int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM segment_embeddings WHERE embedding_run_id=$1`, runID).Scan(&recorded); err != nil {
		return diagnostics.At(err)
	}
	if recorded != expected {
		return ErrInvalidArtifact
	}
	if currentState != "succeeded" {
		if _, err := tx.Exec(ctx, `UPDATE segment_embeddings e SET is_current=false FROM embedding_runs old WHERE old.id=e.embedding_run_id AND old.document_id=$1 AND e.is_current`, documentID); err != nil {
			return diagnostics.At(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE segment_embeddings SET is_current=true WHERE embedding_run_id=$1`, runID); err != nil {
			return diagnostics.At(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE embedding_runs SET status='succeeded',updated_at=now() WHERE id=$1 AND status='processing'`, runID); err != nil {
			return diagnostics.At(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE job_attempts SET state='succeeded',completed_at=now() WHERE id=$1`, attemptID); err != nil {
			return diagnostics.At(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1`, jobID); err != nil {
			return diagnostics.At(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE documents SET embedding_processing_state='succeeded',updated_at=now() WHERE id=$1`, documentID); err != nil {
			return diagnostics.At(err)
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}
