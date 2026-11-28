package discovery

import (
	"context"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// ANNPassageTextStore dereferences only already-selected ANN references using
// the same exact worker query profile and hard-date constraints as retrieval.
// It is internal evidence, not a scored or response-authorized result.
type ANNPassageTextStore interface {
	LoadANNPassageTexts(context.Context, uuid.UUID, ANNQuery, []ANNCandidate) ([]StructuredPassageText, error)
}

type PostgresANNPassageText struct{ DB *pgxpool.Pool }

// LoadANNPassageTexts returns nothing unless every requested segment remains
// permitted, active, hash-matched and in the latest successful visual document
// revision. The page list comes only from linked current transcription spans,
// not from embedding similarity or interpolated page numbers. A missing row
// after revocation is a changed source, never an empty-result substitution.
func (s PostgresANNPassageText) LoadANNPassageTexts(ctx context.Context, user uuid.UUID, q ANNQuery, segments []ANNCandidate) ([]StructuredPassageText, error) {
	if user == uuid.Nil || q.validate() != nil || len(segments) == 0 || len(segments) > MaxANNCandidateSegments {
		return nil, ErrANNUnavailable
	}
	ids := make([]uuid.UUID, 0, len(segments))
	expected := map[uuid.UUID]ANNCandidate{}
	for _, segment := range segments {
		if segment.DocumentID == uuid.Nil || segment.SegmentID == uuid.Nil || segment.EmbeddingID == uuid.Nil ||
			segment.EmbeddingRunID == uuid.Nil || segment.SegmentationRunID == uuid.Nil ||
			segment.FirstSpanID == uuid.Nil || segment.LastSpanID == uuid.Nil || !validDigest(segment.ContentSHA256) ||
			expected[segment.SegmentID].SegmentID != uuid.Nil {
			return nil, ErrInvalidCandidate
		}
		expected[segment.SegmentID] = segment
		ids = append(ids, segment.SegmentID)
	}
	if s.DB == nil {
		return nil, ErrANNUnavailable
	}
	hard, before, after, _ := structuredHardDateBounds(q.Date)
	rows, err := s.DB.Query(ctx, `WITH wanted AS (
          SELECT segment_id,position FROM unnest($2::uuid[]) WITH ORDINALITY AS requested(segment_id,position)
        ) SELECT wanted.segment_id,document.id,segment.content,segmentation.id,run.id,e.id,
                 segment.first_span_id,segment.last_span_id,e.content_sha256,
                 ARRAY(SELECT page_number FROM (
                   SELECT DISTINCT page.page_number FROM document_spans span
                   JOIN page_spans link ON link.span_id=span.id
                   JOIN pages page ON page.id=link.page_id AND page.document_id=document.id
                   WHERE span.transcription_version_id=transcription.id
                     AND span.ordinal>=first_span.ordinal AND span.ordinal<=last_span.ordinal
                   ORDER BY page_number LIMIT $8
                 ) cited) AS pages
        FROM wanted
        JOIN document_segments segment ON segment.id=wanted.segment_id
        JOIN segmentation_runs segmentation ON segmentation.id=segment.segmentation_run_id AND segmentation.status='succeeded'
        JOIN documents document ON document.id=segmentation.document_id AND document.upload_state='uploaded' AND document.medium='visual'
        JOIN document_permissions access ON access.document_id=document.id AND access.user_id=$1
        JOIN normalization_versions normalized ON normalized.id=segmentation.normalization_version_id
          AND normalized.document_id=document.id AND normalized.status='succeeded'
        JOIN transcription_versions transcription ON transcription.id=normalized.transcription_version_id
          AND transcription.document_id=document.id AND transcription.status='succeeded'
        JOIN document_spans first_span ON first_span.id=segment.first_span_id AND first_span.transcription_version_id=transcription.id
        JOIN document_spans last_span ON last_span.id=segment.last_span_id AND last_span.transcription_version_id=transcription.id
          AND first_span.ordinal<=last_span.ordinal
        JOIN segment_embeddings e ON e.segment_id=segment.id AND e.is_current
          AND e.content_sha256=encode(sha256(convert_to(segment.content,'UTF8')),'hex') AND e.dimensions=$7
        JOIN embedding_runs run ON run.id=e.embedding_run_id AND run.segmentation_run_id=segmentation.id
          AND run.document_id=document.id AND run.status='succeeded' AND run.provider_type=$3
          AND run.model=$4 AND run.model_version=$5 AND run.configuration_version=$6
          AND run.dimensions=$7 AND run.metric='cosine' AND run.embedding_space_id=$13
        WHERE transcription.id=(SELECT latest.id FROM transcription_versions latest
              WHERE latest.document_id=document.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND normalized.id=(SELECT latest.id FROM normalization_versions latest
              WHERE latest.document_id=document.id AND latest.transcription_version_id=transcription.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND segmentation.id=(SELECT latest.id FROM segmentation_runs latest
              WHERE latest.document_id=document.id AND latest.normalization_version_id=normalized.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND (NOT $10::boolean OR (document.document_date IS NOT NULL
               AND ($11::date IS NULL OR (CASE WHEN document.document_date_precision='year'
                   THEN make_date(extract(year FROM document.document_date)::int,12,31)
                   ELSE document.document_date END) < $11::date)
               AND ($12::date IS NULL OR document.document_date > $12::date)))
          AND octet_length(segment.content)<=$9
        ORDER BY wanted.position`, user, ids, q.Embedding.ProviderType, q.Embedding.Model, q.Embedding.ModelVersion,
		q.Embedding.ConfigurationVersion, q.Embedding.Dimensions, MaxMatchingPages+1, maxStructuredPassageBytes, hard, before, after, q.Embedding.EmbeddingSpaceID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	out := make([]StructuredPassageText, 0, len(segments))
	seen := map[uuid.UUID]bool{}
	for rows.Next() {
		var segmentID, docID, segRun, embRun, embeddingID, first, last uuid.UUID
		var content, hash string
		var pages []int32
		if err := rows.Scan(&segmentID, &docID, &content, &segRun, &embRun, &embeddingID, &first, &last, &hash, &pages); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		original, ok := expected[segmentID]
		if !ok || seen[segmentID] || original.DocumentID != docID || original.SegmentationRunID != segRun ||
			original.EmbeddingRunID != embRun || original.EmbeddingID != embeddingID || original.FirstSpanID != first ||
			original.LastSpanID != last || original.ContentSHA256 != hash || !utf8.ValidString(content) {
			rows.Close()
			return nil, ErrStructuredEvidenceChanged
		}
		seen[segmentID] = true
		item := StructuredPassageText{DocumentID: docID, SegmentID: segmentID, Snippet: boundedStructuredSnippet(content),
			Pages: []int{}, PagesLimited: len(pages) > MaxMatchingPages}
		for index, page := range pages {
			if index >= MaxMatchingPages {
				break
			}
			if page < 1 || index > 0 && int(page) <= item.Pages[index-1] {
				rows.Close()
				return nil, ErrStructuredEvidenceChanged
			}
			item.Pages = append(item.Pages, int(page))
		}
		if item.Snippet == "" {
			rows.Close()
			return nil, ErrStructuredEvidenceChanged
		}
		out = append(out, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if len(out) != len(segments) {
		return nil, ErrStructuredEvidenceChanged
	}
	return out, nil
}
