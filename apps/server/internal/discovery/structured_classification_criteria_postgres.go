package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// LoadClassificationCriteria checks each requested emotion/theme separately.
// The shared authorization/completeness relation must verify EVERY segment
// before a missing label may be called a nonmatch. No excerpt cap or model
// proposal can prove absent document evidence.
func (s PostgresClassifiedEvidence) LoadClassificationCriteria(ctx context.Context, user uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationCriterionStatus, error) {
	if user == uuid.Nil {
		return nil, ErrInvalidCandidate
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	rows, err := s.DB.Query(ctx, classificationStatusRelation+`, requested_labels AS (
      SELECT 'emotion'::text AS criterion,label FROM unnest($4::text[]) AS label
      UNION ALL SELECT 'theme'::text,label FROM unnest($6::text[]) AS label
    ) SELECT sr.id,requested.criterion,requested.label,
        CASE WHEN NOT sr.is_complete_current THEN 'unknown'
          WHEN EXISTS (
            SELECT 1 FROM document_segments seg
            JOIN segment_classifications sc ON sc.segment_id=seg.id AND sc.classification_run_id=sr.classification_run_id
              AND sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
            WHERE seg.segmentation_run_id=sr.segmentation_run_id
              AND ((requested.criterion='emotion' AND
                      (sc.base_emotions ? requested.label OR sc.secondary_emotion=requested.label))
                   OR (requested.criterion='theme' AND sc.themes ? requested.label))
          ) THEN 'matched'
          WHEN requested.criterion='emotion' AND NOT coalesce(sr.taxonomy_manifest->'complete'->'emotions' ? requested.label,false) THEN 'unknown'
          WHEN requested.criterion='theme' AND NOT coalesce(sr.taxonomy_manifest->'complete'->'themes' ? requested.label,false) THEN 'unknown'
          ELSE 'not_matched' END,
        coalesce(sr.classification_run_id,'00000000-0000-0000-0000-000000000000'::uuid),
        coalesce(sr.segmentation_run_id,'00000000-0000-0000-0000-000000000000'::uuid)
      FROM status_relation sr CROSS JOIN requested_labels requested
      ORDER BY sr.id,requested.criterion,requested.label LIMIT $8`,
		user, q.DocumentIDs, len(q.Emotions) > 0, q.Emotions, len(q.Themes) > 0, q.Themes,
		false, MaxStructuredDocuments*(len(q.Emotions)+len(q.Themes)), false, nil, nil)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := []ClassificationCriterionStatus{}
	for rows.Next() {
		var item ClassificationCriterionStatus
		if err := rows.Scan(&item.DocumentID, &item.Criterion, &item.Label, &item.Status, &item.ClassificationRunID, &item.SegmentationRunID); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	return result, nil
}
