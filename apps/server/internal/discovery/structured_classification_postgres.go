package discovery

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresClassifiedEvidence struct{ DB *pgxpool.Pool }

// LoadClassifiedEvidence never uses an old classification to fill a missing
// current run. It rechecks access and matches only the latest successful
// normalization -> segmentation -> classification chain with deployed labels
// and the exact segment-content SHA-256. No public route consumes this yet.
func (s PostgresClassifiedEvidence) LoadClassifiedEvidence(ctx context.Context, user uuid.UUID, q ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error) {
	if user == uuid.Nil {
		return nil, ErrInvalidCandidate
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	requireV3, err := q.requiresV3Theme()
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `WITH matching AS (
      SELECT d.id AS document_id,seg.id AS segment_id,seg.ordinal,
        segmentation.id AS segmentation_run_id,run.id AS classification_run_id,
        seg.first_span_id,seg.last_span_id,sc.base_emotions,sc.secondary_emotion,sc.themes
      FROM documents d
      JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
      JOIN LATERAL (
        SELECT id FROM transcription_versions t
        WHERE t.document_id=d.id AND t.status='succeeded'
        ORDER BY t.updated_at DESC,t.id DESC LIMIT 1
      ) transcription ON true
      JOIN LATERAL (
        SELECT id FROM normalization_versions n
        WHERE n.document_id=d.id AND n.status='succeeded' AND n.transcription_version_id=transcription.id
        ORDER BY n.updated_at DESC,n.id DESC LIMIT 1
      ) normalized ON true
      JOIN LATERAL (
        SELECT id FROM segmentation_runs s
        WHERE s.document_id=d.id AND s.status='succeeded' AND s.normalization_version_id=normalized.id
        ORDER BY s.updated_at DESC,s.id DESC LIMIT 1
      ) segmentation ON true
      JOIN LATERAL (
        SELECT id,emotion_taxonomy_version,theme_taxonomy_version FROM classification_runs c
        WHERE c.document_id=d.id AND c.segmentation_run_id=segmentation.id AND c.status='succeeded'
        ORDER BY c.updated_at DESC,c.id DESC LIMIT 1
      ) run ON run.emotion_taxonomy_version='emotions-v2'
        AND run.theme_taxonomy_version IN ('themes-v2','themes-v3')
        AND (NOT $8::boolean OR run.theme_taxonomy_version='themes-v3')
      JOIN document_segments seg ON seg.segmentation_run_id=segmentation.id
      JOIN segment_classifications sc ON sc.classification_run_id=run.id AND sc.segment_id=seg.id
        AND sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
      WHERE d.id=ANY($2::uuid[]) AND d.upload_state='uploaded' AND d.medium='visual'
        AND (($3::boolean AND (sc.base_emotions ?| $4::text[] OR sc.secondary_emotion=ANY($4::text[]))) OR
             ($5::boolean AND sc.themes ?| $6::text[]))
    ), ranked AS (
      SELECT *,row_number() OVER (PARTITION BY document_id ORDER BY ordinal,segment_id) AS position FROM matching
    ) SELECT document_id,segment_id,segmentation_run_id,classification_run_id,
      first_span_id,last_span_id,base_emotions,secondary_emotion,themes,position
      FROM ranked WHERE position <= $7 ORDER BY document_id,position`,
		user, q.DocumentIDs, len(q.Emotions) > 0, q.Emotions, len(q.Themes) > 0, q.Themes, maxClassifiedSegmentsPerDocument+1, requireV3)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := []ClassifiedDocumentEvidence{}
	byID := map[uuid.UUID]int{}
	requestedEmotions := map[string]bool{}
	requestedThemes := map[string]bool{}
	for _, label := range q.Emotions {
		requestedEmotions[label] = true
	}
	for _, label := range q.Themes {
		requestedThemes[label] = true
	}
	for rows.Next() {
		var segment ClassifiedSegment
		var bases, themes []byte
		var secondary string
		var ordinal int64
		if err := rows.Scan(&segment.DocumentID, &segment.SegmentID, &segment.SegmentationRunID, &segment.ClassificationRunID,
			&segment.FirstSpanID, &segment.LastSpanID, &bases, &secondary, &themes, &ordinal); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		index, ok := byID[segment.DocumentID]
		if !ok {
			index = len(result)
			byID[segment.DocumentID] = index
			result = append(result, ClassifiedDocumentEvidence{DocumentID: segment.DocumentID, Segments: []ClassifiedSegment{}})
		}
		if ordinal > maxClassifiedSegmentsPerDocument {
			result[index].Limited = true
			continue
		}
		var storedBases, storedThemes []string
		if err := json.Unmarshal(bases, &storedBases); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		if err := json.Unmarshal(themes, &storedThemes); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		segment.Emotions = []string{}
		segment.Themes = []string{}
		seenEmotions := map[string]bool{}
		for _, label := range storedBases {
			if requestedEmotions[label] && !seenEmotions[label] {
				segment.Emotions = append(segment.Emotions, label)
				seenEmotions[label] = true
			}
		}
		if requestedEmotions[secondary] && !seenEmotions[secondary] {
			segment.Emotions = append(segment.Emotions, secondary)
		}
		seenThemes := map[string]bool{}
		for _, label := range storedThemes {
			if requestedThemes[label] && !seenThemes[label] {
				segment.Themes = append(segment.Themes, label)
				seenThemes[label] = true
			}
		}
		result[index].Segments = append(result[index].Segments, segment)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	return result, nil
}
