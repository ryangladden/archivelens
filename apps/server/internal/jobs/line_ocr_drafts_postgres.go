package jobs

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func (s *PostgresStore) CreateLineOCRDraft(ctx context.Context, userID, documentID uuid.UUID, source LineRecoverySource, input LinePreviewInput) (LinePreviewResult, error) {
	polygon, err := json.Marshal(input.Polygon)
	if err != nil {
		return LinePreviewResult{}, diagnostics.At(err)
	}
	result := LinePreviewResult{ID: uuid.New(), TranscriptionVersionID: source.TranscriptionVersionID, PageNumber: input.PageNumber, Polygon: input.Polygon, State: "queued"}
	// Bound queued work per editor and document. RecoverySource already checked edit access.
	command, err := s.db.Exec(ctx, `INSERT INTO document_line_ocr_drafts
		(id,document_id,created_by,transcription_version_id,page_number,polygon,source_object_key)
		SELECT $1,$2,$3,$4,$5,$6,$7 WHERE
		EXISTS (SELECT 1 FROM document_permissions WHERE document_id=$2 AND user_id=$3 AND permission IN ('edit','own')) AND
		(SELECT count(*) FROM document_line_ocr_drafts WHERE document_id=$2 AND created_by=$3 AND state IN ('queued','running','ready')) < 10`,
		result.ID, documentID, userID, source.TranscriptionVersionID, input.PageNumber, polygon, source.ObjectKey)
	if err != nil {
		return LinePreviewResult{}, diagnostics.At(err)
	}
	if command.RowsAffected() != 1 {
		var permission string
		err = s.db.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2`, documentID, userID).Scan(&permission)
		if errors.Is(err, pgx.ErrNoRows) {
			return LinePreviewResult{}, ErrNotFound
		}
		if err != nil {
			return LinePreviewResult{}, diagnostics.At(err)
		}
		if !canReviewSuggestion(permission) {
			return LinePreviewResult{}, ErrForbidden
		}
		return LinePreviewResult{}, ErrLineDraftLimit
	}
	return result, nil
}

func (s *PostgresStore) ListLineOCRDrafts(ctx context.Context, userID, documentID uuid.UUID) ([]LinePreviewResult, error) {
	var permission string
	err := s.db.QueryRow(ctx, `SELECT permission FROM document_permissions WHERE document_id=$1 AND user_id=$2`, documentID, userID).Scan(&permission)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if !canReviewSuggestion(permission) {
		return nil, ErrForbidden
	}
	rows, err := s.db.Query(ctx, `SELECT id,transcription_version_id,page_number,polygon,state,coalesce(text,'')
		FROM document_line_ocr_drafts WHERE document_id=$1 AND created_by=$2 AND state <> 'applied'
		ORDER BY created_at DESC LIMIT 30`, documentID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	items := []LinePreviewResult{}
	for rows.Next() {
		var item LinePreviewResult
		var polygon []byte
		if err := rows.Scan(&item.ID, &item.TranscriptionVersionID, &item.PageNumber, &polygon, &item.State, &item.Text); err != nil {
			return nil, diagnostics.At(err)
		}
		if err := json.Unmarshal(polygon, &item.Polygon); err != nil {
			return nil, diagnostics.At(err)
		}
		items = append(items, item)
	}
	return items, diagnostics.At(rows.Err())
}

func (s *PostgresStore) DeleteLineOCRDraft(ctx context.Context, userID, documentID, draftID uuid.UUID) error {
	command, err := s.db.Exec(ctx, `DELETE FROM document_line_ocr_drafts WHERE id=$1 AND document_id=$2 AND created_by=$3 AND state <> 'applied'`, draftID, documentID, userID)
	if err != nil {
		return diagnostics.At(err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ClaimLineOCRDraft(ctx context.Context) (*LineOCRDraft, error) {
	if _, err := s.db.Exec(ctx, `UPDATE document_line_ocr_drafts SET state='failed',lease_expires_at=NULL,updated_at=now()
		WHERE state='running' AND lease_expires_at < now() AND attempt_count >= 3`); err != nil {
		return nil, diagnostics.At(err)
	}
	var draft LineOCRDraft
	var polygon []byte
	draft.AttemptID = uuid.New()
	err := s.db.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM document_line_ocr_drafts WHERE state='queued'
			OR (state='running' AND lease_expires_at < now() AND attempt_count < 3)
		ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE document_line_ocr_drafts d SET state='running',attempt_id=$1,attempt_count=attempt_count+1,
			lease_expires_at=now()+interval '3 minutes',updated_at=now()
		FROM candidate WHERE d.id=candidate.id
		RETURNING d.id,d.transcription_version_id,d.page_number,d.polygon,d.source_object_key`, draft.AttemptID).
		Scan(&draft.ID, &draft.TranscriptionVersionID, &draft.PageNumber, &polygon, &draft.ObjectKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if err := json.Unmarshal(polygon, &draft.Polygon); err != nil {
		return nil, diagnostics.At(err)
	}
	return &draft, nil
}

func (s *PostgresStore) FinishLineOCRDraft(ctx context.Context, draftID, attemptID uuid.UUID, content string, retryable bool) error {
	state := "ready"
	if content == "" {
		state = "failed"
	}
	command, err := s.db.Exec(ctx, `UPDATE document_line_ocr_drafts SET
		state=CASE WHEN $3='failed' AND $4 AND attempt_count<3 THEN 'queued' ELSE $3 END,
		text=CASE WHEN $3='ready' THEN $5 ELSE NULL END,lease_expires_at=NULL,updated_at=now()
		WHERE id=$1 AND attempt_id=$2 AND state='running'`, draftID, attemptID, state, retryable, content)
	if err != nil {
		return diagnostics.At(err)
	}
	if command.RowsAffected() != 1 {
		// A dismissed draft or superseded lease may finish late; neither may revive it.
		return nil
	}
	return nil
}
