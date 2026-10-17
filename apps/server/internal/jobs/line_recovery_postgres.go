package jobs

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func (s *PostgresStore) RecoverySource(ctx context.Context, userID, documentID uuid.UUID, pageNumber int) (LineRecoverySource, error) {
	var permission string
	err := s.db.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return LineRecoverySource{}, ErrNotFound
	}
	if err != nil {
		return LineRecoverySource{}, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return LineRecoverySource{}, ErrForbidden
	}
	var source LineRecoverySource
	err = s.db.QueryRow(ctx, `
		SELECT v.id, a.object_key FROM transcription_versions v
		JOIN documents d ON d.id=v.document_id AND d.normalization_processing_state='succeeded'
		JOIN pages p ON p.document_id=v.document_id AND p.page_number=$2
		JOIN artifacts a ON a.document_id=v.document_id AND a.page_number=p.page_number
			AND a.kind='transcription_source' AND a.state='available'
		JOIN jobs artifact_job ON artifact_job.document_id=v.document_id
			AND artifact_job.job_type='artifacts' AND artifact_job.state='succeeded'
			AND artifact_job.current_attempt_id=a.attempt_id
		WHERE v.document_id=$1 AND v.status='succeeded' AND v.method='paddleocr'
			AND v.id=(SELECT id FROM transcription_versions WHERE document_id=$1 AND status='succeeded' ORDER BY created_at DESC LIMIT 1)
			AND EXISTS (SELECT 1 FROM normalization_versions n WHERE n.document_id=$1
				AND n.transcription_version_id=v.id AND n.status='succeeded'
				AND n.id=(SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1))
		ORDER BY artifact_job.updated_at DESC LIMIT 1`, documentID, pageNumber).Scan(&source.TranscriptionVersionID, &source.ObjectKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return LineRecoverySource{}, ErrInvalidState
	}
	return source, diagnostics.At(err)
}

func (s *PostgresStore) ConfirmRecoveredLine(ctx context.Context, userID, documentID uuid.UUID, input RecoveredLineInput) (RecoveredLineResult, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	var normalizationState string
	err = tx.QueryRow(ctx, `SELECT normalization_processing_state FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&normalizationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecoveredLineResult{}, ErrNotFound
	}
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	var permission string
	err = tx.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecoveredLineResult{}, ErrNotFound
	}
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return RecoveredLineResult{}, ErrForbidden
	}
	if input.DraftID != nil {
		var draftPolygon []byte
		var draftPage int
		var draftVersion uuid.UUID
		err = tx.QueryRow(ctx, `SELECT transcription_version_id,page_number,polygon FROM document_line_ocr_drafts
			WHERE id=$1 AND document_id=$2 AND created_by=$3 AND state='ready' FOR UPDATE`,
			*input.DraftID, documentID, userID).Scan(&draftVersion, &draftPage, &draftPolygon)
		if errors.Is(err, pgx.ErrNoRows) {
			return RecoveredLineResult{}, ErrInvalidLine
		}
		if err != nil {
			return RecoveredLineResult{}, diagnostics.At(err)
		}
		var polygon RelativePolygon
		if err := json.Unmarshal(draftPolygon, &polygon); err != nil {
			return RecoveredLineResult{}, diagnostics.At(err)
		}
		if draftVersion != input.TranscriptionVersionID || draftPage != input.PageNumber || polygon != input.Polygon {
			return RecoveredLineResult{}, ErrInvalidLine
		}
	}
	if normalizationState != "succeeded" {
		return RecoveredLineResult{}, ErrInvalidState
	}
	var versionID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT v.id FROM transcription_versions v
		JOIN pages p ON p.document_id=v.document_id AND p.page_number=$3
		WHERE v.id=$1 AND v.document_id=$2 AND v.method='paddleocr' AND v.status='succeeded'
			AND v.id=(SELECT id FROM transcription_versions WHERE document_id=$2 AND status='succeeded' ORDER BY created_at DESC LIMIT 1)
			AND EXISTS (SELECT 1 FROM normalization_versions n WHERE n.document_id=$2
				AND n.transcription_version_id=v.id AND n.status='succeeded'
				AND n.id=(SELECT id FROM normalization_versions WHERE document_id=$2 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1))`,
		input.TranscriptionVersionID, documentID, input.PageNumber).Scan(&versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecoveredLineResult{}, ErrInvalidState
	}
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}

	var previousID, nextID *uuid.UUID
	if input.AfterSpanID != nil {
		var anchorID uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT s.id FROM document_spans s
			JOIN page_spans ps ON ps.span_id=s.id
			JOIN pages p ON p.id=ps.page_id
			WHERE s.id=$1 AND s.transcription_version_id=$2 AND p.page_number=$3`,
			*input.AfterSpanID, versionID, input.PageNumber).Scan(&anchorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return RecoveredLineResult{}, ErrInvalidLine
		}
		if err != nil {
			return RecoveredLineResult{}, diagnostics.At(err)
		}
		previousID = &anchorID
	} else {
		var id uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT s.id FROM document_spans s JOIN page_spans ps ON ps.span_id=s.id
			JOIN pages p ON p.id=ps.page_id
			WHERE s.transcription_version_id=$1 AND p.page_number<$2
			ORDER BY p.page_number DESC,s.reading_order DESC,s.ordinal DESC LIMIT 1`,
			versionID, input.PageNumber).Scan(&id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return RecoveredLineResult{}, diagnostics.At(err)
		}
		if err == nil {
			previousID = &id
		}
	}
	var next uuid.UUID
	if previousID != nil {
		err = tx.QueryRow(ctx, `
			SELECT id FROM document_spans WHERE transcription_version_id=$1
				AND (reading_order,ordinal)>(SELECT reading_order,ordinal FROM document_spans WHERE id=$2)
			ORDER BY reading_order,ordinal LIMIT 1`, versionID, previousID).Scan(&next)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT s.id FROM document_spans s JOIN page_spans ps ON ps.span_id=s.id
			JOIN pages p ON p.id=ps.page_id
			WHERE s.transcription_version_id=$1 AND p.page_number>=$2
			ORDER BY p.page_number,s.reading_order,s.ordinal LIMIT 1`, versionID, input.PageNumber).Scan(&next)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	if err == nil {
		nextID = &next
	}

	polygon, err := json.Marshal(input.Polygon)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	var existingSpanID uuid.UUID
	var existingContent string
	err = tx.QueryRow(ctx, `
		SELECT s.id,r.content FROM document_recovered_lines r
		JOIN document_spans s ON s.recovered_line_id=r.id AND s.transcription_version_id=$1
		WHERE r.document_id=$2 AND r.page_number=$3 AND r.polygon=$4::jsonb`,
		versionID, documentID, input.PageNumber, string(polygon)).Scan(&existingSpanID, &existingContent)
	if err == nil {
		if existingContent != input.Content {
			return RecoveredLineResult{}, ErrLineExists
		}
		if input.DraftID != nil {
			if _, err = tx.Exec(ctx, `UPDATE document_line_ocr_drafts SET state='applied',updated_at=now() WHERE id=$1`, *input.DraftID); err != nil {
				return RecoveredLineResult{}, diagnostics.At(err)
			}
			if err = tx.Commit(ctx); err != nil {
				return RecoveredLineResult{}, diagnostics.At(err)
			}
		}
		return RecoveredLineResult{SpanID: existingSpanID, AlreadyExists: true}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	lineID, spanID := uuid.New(), uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO document_recovered_lines (id,document_id,page_number,polygon,content,reading_order,created_by)
		VALUES ($1,$2,$3,$4,$5,
			CASE WHEN $6::uuid IS NULL AND $7::uuid IS NULL THEN 0::numeric
				WHEN $6::uuid IS NULL THEN ((SELECT reading_order FROM document_spans WHERE id=$7)
					+ceil((SELECT reading_order FROM document_spans WHERE id=$7))-1)/2
				WHEN $7::uuid IS NULL THEN ((SELECT reading_order FROM document_spans WHERE id=$6)
					+floor((SELECT reading_order FROM document_spans WHERE id=$6))+1)/2
				ELSE ((SELECT reading_order FROM document_spans WHERE id=$6)
					+(SELECT reading_order FROM document_spans WHERE id=$7))/2 END,$8)`,
		lineID, documentID, input.PageNumber, polygon, input.Content, previousID, nextID, userID)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO document_spans (id,transcription_version_id,ordinal,reading_order,span_type,
			original_transcription,content,source_geometry,recovered_line_id)
		SELECT $1,$2,COALESCE((SELECT max(ordinal)+1 FROM document_spans WHERE transcription_version_id=$2),0),
			r.reading_order,'visual_line',r.content,r.content,
			jsonb_build_object('unit','relative','points',r.polygon),r.id
		FROM document_recovered_lines r WHERE r.id=$3`, spanID, versionID, lineID)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO page_spans (page_id,span_id,ordinal_on_page)
		SELECT p.id,$1,s.ordinal FROM pages p JOIN document_spans s ON s.id=$1
		WHERE p.document_id=$2 AND p.page_number=$3`, spanID, documentID, input.PageNumber)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	inserted, err := tx.Exec(ctx, `
		INSERT INTO span_normalizations (normalization_version_id,span_id,normalized_content)
		SELECT n.id,$1,$2 FROM normalization_versions n
		WHERE n.transcription_version_id=$3 AND n.status='succeeded'
			AND n.id=(SELECT id FROM normalization_versions WHERE document_id=$4 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)`,
		spanID, input.Content, versionID, documentID)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	if inserted.RowsAffected() != 1 {
		return RecoveredLineResult{}, ErrInvalidState
	}
	updated, err := tx.Exec(ctx, `UPDATE normalization_versions SET expected_span_count=expected_span_count+1,updated_at=now()
		WHERE document_id=$1 AND transcription_version_id=$2 AND status='succeeded'
			AND id=(SELECT id FROM normalization_versions WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)`,
		documentID, versionID)
	if err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	if updated.RowsAffected() != 1 {
		return RecoveredLineResult{}, ErrInvalidState
	}
	if err = cancelActiveSegmentationJobs(ctx, tx, documentID); err != nil {
		return RecoveredLineResult{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE segmentation_runs SET status='stale',updated_at=now()
		WHERE document_id=$1 AND status='succeeded'`, documentID); err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET segmentation_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	queued, err := createFollowingJob(ctx, tx, documentID, "segmentation")
	if err != nil {
		return RecoveredLineResult{}, err
	}
	if input.DraftID != nil {
		if _, err = tx.Exec(ctx, `UPDATE document_line_ocr_drafts SET state='applied',updated_at=now() WHERE id=$1`, *input.DraftID); err != nil {
			return RecoveredLineResult{}, diagnostics.At(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return RecoveredLineResult{}, diagnostics.At(err)
	}
	return RecoveredLineResult{SpanID: spanID, SegmentationJob: &queued}, nil
}
