package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// FilterCurrentClassifiedCandidates selects only verified current matches
// among the supplied bounded IDs; it cannot discover documents outside the
// input set or serve as the independent taxonomy candidate source.
func (s PostgresClassifiedEvidence) FilterCurrentClassifiedCandidates(ctx context.Context, user uuid.UUID, q ClassificationEvidenceQuery) ([]uuid.UUID, error) {
	statuses, err := s.LoadClassificationStatus(ctx, user, q)
	if err != nil {
		return nil, err
	}
	matched := make(map[uuid.UUID]bool, len(statuses))
	for _, status := range statuses {
		if status.Status == "matched" {
			matched[status.DocumentID] = true
		}
	}
	result := []uuid.UUID{}
	for _, id := range q.DocumentIDs {
		if matched[id] {
			result = append(result, id)
		}
	}
	return result, nil
}

// This permission-scoped relation is shared by per-label status, bounded
// evidence, and taxonomy candidate reads. A stored positive is usable by key
// across definition revisions; absent evidence is a nonmatch only when that
// key has complete per-segment coverage. The all-documents source must not
// apply a global top-k before this authorization/revision predicate.
const classificationStatusRelation = `WITH status_relation AS (
    SELECT d.id,d.updated_at,run.id AS classification_run_id,segmentation.id AS segmentation_run_id,
      CASE WHEN quality.is_complete_current THEN CASE
          WHEN coalesce(stats.matches,false) THEN 'matched'
          WHEN NOT EXISTS (SELECT 1 FROM unnest($4::text[]) selected(label)
            WHERE NOT coalesce(run.taxonomy_manifest->'complete'->'emotions' ? selected.label,false))
            AND NOT EXISTS (SELECT 1 FROM unnest($6::text[]) selected(label)
            WHERE NOT coalesce(run.taxonomy_manifest->'complete'->'themes' ? selected.label,false))
          THEN 'not_matched'
          ELSE 'unknown' END
        ELSE 'unknown' END AS status,
      quality.is_complete_current,
      run.taxonomy_manifest AS taxonomy_manifest
      FROM documents d
      JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
      LEFT JOIN LATERAL (
        SELECT id FROM transcription_versions t WHERE t.document_id=d.id AND t.status='succeeded'
        ORDER BY t.updated_at DESC,t.id DESC LIMIT 1
      ) transcription ON true
      LEFT JOIN LATERAL (
        SELECT id FROM normalization_versions n WHERE n.document_id=d.id AND n.status='succeeded'
          AND n.transcription_version_id=transcription.id
        ORDER BY n.updated_at DESC,n.id DESC LIMIT 1
      ) normalized ON true
      LEFT JOIN LATERAL (
        SELECT id,expected_segment_count FROM segmentation_runs segmentation
        WHERE segmentation.document_id=d.id AND segmentation.normalization_version_id=normalized.id
          AND segmentation.status='succeeded'
        ORDER BY segmentation.updated_at DESC,segmentation.id DESC LIMIT 1
      ) segmentation ON true
      LEFT JOIN LATERAL (
        SELECT id,expected_segment_count,emotion_taxonomy_version,theme_taxonomy_version,
          to_jsonb(run)->'taxonomy_manifest' AS taxonomy_manifest
        FROM classification_runs run
        WHERE run.document_id=d.id AND run.segmentation_run_id=segmentation.id AND run.status='succeeded'
        ORDER BY run.updated_at DESC,run.id DESC LIMIT 1
      ) run ON true
      LEFT JOIN LATERAL (
        SELECT count(seg.id) AS segment_count,
          count(DISTINCT seg.id) FILTER (WHERE sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')) AS valid_count,
          bool_or(sc.segment_id IS NOT NULL AND
            sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex') AND
            (($3::boolean AND (sc.base_emotions ?| $4::text[] OR sc.secondary_emotion=ANY($4::text[]))) OR
             ($5::boolean AND sc.themes ?| $6::text[]))) AS matches
        FROM document_segments seg
        LEFT JOIN segment_classifications sc ON sc.classification_run_id=run.id AND sc.segment_id=seg.id
        WHERE seg.segmentation_run_id=segmentation.id
      ) stats ON true
      CROSS JOIN LATERAL (
        SELECT run.id IS NOT NULL
          AND run.emotion_taxonomy_version='emotions-v2' AND run.theme_taxonomy_version IN ('themes-v2','themes-v3')
          AND run.expected_segment_count>0
          AND segmentation.expected_segment_count=run.expected_segment_count
          AND stats.segment_count=run.expected_segment_count
          AND stats.valid_count=run.expected_segment_count
          AND (SELECT count(*) FROM segment_classifications all_rows WHERE all_rows.classification_run_id=run.id)=run.expected_segment_count
          AS is_complete_current
      ) quality
      WHERE ($7::boolean OR d.id=ANY($2::uuid[])) AND d.upload_state='uploaded' AND d.medium='visual'
        AND (NOT $9::boolean OR (d.document_date IS NOT NULL
          AND ($10::date IS NULL OR (CASE WHEN d.document_date_precision='year'
            THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) < $10::date)
          AND ($11::date IS NULL OR d.document_date > $11::date)))
    )`

// LoadClassificationStatus combines requested labels as OR alternatives: any
// current positive wins, while a nonmatch requires complete score coverage for
// every requested key. Missing/stale runs and unassessed alternatives remain
// unknown. An inaccessible document never receives a status.
func (s PostgresClassifiedEvidence) LoadClassificationStatus(ctx context.Context, user uuid.UUID, q ClassificationEvidenceQuery) ([]ClassificationStatus, error) {
	if user == uuid.Nil {
		return nil, ErrInvalidCandidate
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	rows, err := s.DB.Query(ctx, classificationStatusRelation+`
        SELECT id,status FROM status_relation ORDER BY id LIMIT $8`,
		user, q.DocumentIDs, len(q.Emotions) > 0, q.Emotions, len(q.Themes) > 0, q.Themes, false, MaxStructuredDocuments, false, nil, nil)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := []ClassificationStatus{}
	for rows.Next() {
		var item ClassificationStatus
		if err := rows.Scan(&item.DocumentID, &item.Status); err != nil {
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
