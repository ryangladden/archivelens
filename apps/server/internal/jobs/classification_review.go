package jobs

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type SegmentTag struct {
	SegmentID        uuid.UUID `json:"segment_id"`
	Ordinal          int       `json:"ordinal"`
	FirstSpanID      uuid.UUID `json:"first_span_id"`
	PageNumber       int       `json:"page_number,omitempty"`
	BaseEmotions     []string  `json:"base_emotions"`
	SecondaryEmotion string    `json:"secondary_emotion"`
	Themes           []string  `json:"themes"`
}
type ClassificationView struct {
	State    string       `json:"state"`
	Segments []SegmentTag `json:"segments"`
}

func (s *Service) DocumentClassifications(ctx context.Context, userID, documentID uuid.UUID) (ClassificationView, error) {
	return s.store.DocumentClassifications(ctx, userID, documentID)
}
func (s *Service) Reclassify(ctx context.Context, userID, documentID uuid.UUID) (QueuedJob, error) {
	queued, err := s.store.StartReclassification(ctx, userID, documentID)
	if err != nil {
		return QueuedJob{}, err
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return queued, &QueueDispatchError{DocumentID: queued.DocumentID, JobID: queued.JobID, AttemptID: queued.AttemptID, Err: errors.Join(ErrQueueUnavailable, diagnostics.At(err))}
	}
	return queued, nil
}

func (s *PostgresStore) DocumentClassifications(ctx context.Context, userID, documentID uuid.UUID) (ClassificationView, error) {
	result := ClassificationView{Segments: []SegmentTag{}}
	err := s.db.QueryRow(ctx, `SELECT d.classification_processing_state FROM documents d JOIN document_permissions p ON p.document_id=d.id AND p.user_id=$2 WHERE d.id=$1`, documentID, userID).Scan(&result.State)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClassificationView{}, ErrNotFound
	}
	if err != nil {
		return ClassificationView{}, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, `SELECT seg.id,seg.ordinal,seg.first_span_id,COALESCE((SELECT min(p.page_number) FROM page_spans ps JOIN pages p ON p.id=ps.page_id WHERE ps.span_id=seg.first_span_id),0),sc.base_emotions,sc.secondary_emotion,sc.themes
 FROM classification_runs r JOIN segment_classifications sc ON sc.classification_run_id=r.id JOIN document_segments seg ON seg.id=sc.segment_id
 WHERE r.document_id=$1 AND r.status='succeeded' AND r.segmentation_run_id=(SELECT id FROM segmentation_runs WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
 AND r.id=(SELECT id FROM classification_runs WHERE document_id=$1 AND status='succeeded' AND segmentation_run_id=r.segmentation_run_id ORDER BY updated_at DESC LIMIT 1)
 ORDER BY seg.ordinal`, documentID)
	if err != nil {
		return ClassificationView{}, diagnostics.At(err)
	}
	defer rows.Close()
	for rows.Next() {
		var tag SegmentTag
		var bases, themes []byte
		if err := rows.Scan(&tag.SegmentID, &tag.Ordinal, &tag.FirstSpanID, &tag.PageNumber, &bases, &tag.SecondaryEmotion, &themes); err != nil {
			return ClassificationView{}, diagnostics.At(err)
		}
		if err := json.Unmarshal(bases, &tag.BaseEmotions); err != nil {
			return ClassificationView{}, diagnostics.At(err)
		}
		if err := json.Unmarshal(themes, &tag.Themes); err != nil {
			return ClassificationView{}, diagnostics.At(err)
		}
		result.Segments = append(result.Segments, tag)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) StartReclassification(ctx context.Context, userID, documentID uuid.UUID) (QueuedJob, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var permission, segmentationState string
	err = tx.QueryRow(ctx, `SELECT p.permission,d.segmentation_processing_state FROM documents d JOIN document_permissions p ON p.document_id=d.id AND p.user_id=$2 WHERE d.id=$1 FOR UPDATE OF d`, documentID, userID).Scan(&permission, &segmentationState)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedJob{}, ErrNotFound
	}
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if permission != "edit" && permission != "own" {
		return QueuedJob{}, ErrForbidden
	}
	if segmentationState != "succeeded" {
		return QueuedJob{}, ErrInvalidState
	}
	var hasActive bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE document_id=$1 AND job_type='classification' AND state IN ('queued','dispatching','accepted','running'))`, documentID).Scan(&hasActive)
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if hasActive {
		return QueuedJob{}, ErrInvalidState
	}
	queued, err := createFollowingJob(ctx, tx, documentID, "classification")
	if err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET classification_processing_state='queued',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QueuedJob{}, diagnostics.At(err)
	}
	return queued, nil
}
