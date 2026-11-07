package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// MaxFusedSpanRangeReferences bounds all current ANN segments plus at most
// three current classified segments for each bounded structured document.
// This is internal geometry, not an embedding or classification score.
const MaxFusedSpanRangeReferences = MaxANNCandidateSegments + MaxStructuredDocuments*maxClassifiedSegmentsPerDocument

type SpanRangeReference struct {
	DocumentID        uuid.UUID
	SegmentID         uuid.UUID
	SegmentationRunID uuid.UUID
	FirstSpanID       uuid.UUID
	LastSpanID        uuid.UUID
}

type CurrentSegmentSpanRange struct {
	SpanRangeReference
	FirstOrdinal int
	LastOrdinal  int
}

type CurrentSpanRangeStore interface {
	LoadCurrentSegmentSpanRanges(context.Context, uuid.UUID, []SpanRangeReference) ([]CurrentSegmentSpanRange, error)
}

type PostgresCurrentSpanRanges struct{ DB *pgxpool.Pool }

// The current span ordinals come from the same permitted transcription and
// normalization revision as the current segment. UUID ordering is NEVER used
// as text order. All supplied references must remain current and authorized;
// missing/changed/revoked spans fail the entire read rather than implying a
// negative match. Candidate source/revalidation and final HTTP checks remain
// separate; this reader does not prove ANN profile or classification labels.
func (s PostgresCurrentSpanRanges) LoadCurrentSegmentSpanRanges(ctx context.Context, user uuid.UUID, refs []SpanRangeReference) ([]CurrentSegmentSpanRange, error) {
	if user == uuid.Nil || len(refs) == 0 || len(refs) > MaxFusedSpanRangeReferences {
		return nil, ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, 0, len(refs))
	expected := map[uuid.UUID]SpanRangeReference{}
	for _, ref := range refs {
		if ref.DocumentID == uuid.Nil || ref.SegmentID == uuid.Nil || ref.SegmentationRunID == uuid.Nil ||
			ref.FirstSpanID == uuid.Nil || ref.LastSpanID == uuid.Nil || expected[ref.SegmentID].SegmentID != uuid.Nil {
			return nil, ErrInvalidCandidate
		}
		expected[ref.SegmentID] = ref
		ids = append(ids, ref.SegmentID)
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	rows, err := s.DB.Query(ctx, `WITH wanted AS (
          SELECT segment_id,position FROM unnest($2::uuid[]) WITH ORDINALITY AS requested(segment_id,position)
        ) SELECT wanted.segment_id,document.id,segmentation.id,segment.first_span_id,segment.last_span_id,
                 first_span.ordinal,last_span.ordinal
        FROM wanted
        JOIN document_segments segment ON segment.id=wanted.segment_id
        JOIN segmentation_runs segmentation ON segmentation.id=segment.segmentation_run_id AND segmentation.status='succeeded'
        JOIN documents document ON document.id=segmentation.document_id
          AND document.upload_state='uploaded' AND document.medium='visual'
        JOIN document_permissions access ON access.document_id=document.id AND access.user_id=$1
        JOIN normalization_versions normalized ON normalized.id=segmentation.normalization_version_id
          AND normalized.document_id=document.id AND normalized.status='succeeded'
        JOIN transcription_versions transcription ON transcription.id=normalized.transcription_version_id
          AND transcription.document_id=document.id AND transcription.status='succeeded'
        JOIN document_spans first_span ON first_span.id=segment.first_span_id
          AND first_span.transcription_version_id=transcription.id
        JOIN document_spans last_span ON last_span.id=segment.last_span_id
          AND last_span.transcription_version_id=transcription.id AND first_span.ordinal<=last_span.ordinal
        WHERE transcription.id=(SELECT latest.id FROM transcription_versions latest
              WHERE latest.document_id=document.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND normalized.id=(SELECT latest.id FROM normalization_versions latest
              WHERE latest.document_id=document.id AND latest.transcription_version_id=transcription.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
          AND segmentation.id=(SELECT latest.id FROM segmentation_runs latest
              WHERE latest.document_id=document.id AND latest.normalization_version_id=normalized.id AND latest.status='succeeded'
              ORDER BY latest.updated_at DESC,latest.id DESC LIMIT 1)
        ORDER BY wanted.position`, user, ids)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := make([]CurrentSegmentSpanRange, 0, len(refs))
	seen := map[uuid.UUID]bool{}
	for rows.Next() {
		var item CurrentSegmentSpanRange
		if err := rows.Scan(&item.SegmentID, &item.DocumentID, &item.SegmentationRunID, &item.FirstSpanID, &item.LastSpanID,
			&item.FirstOrdinal, &item.LastOrdinal); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		original, ok := expected[item.SegmentID]
		if !ok || seen[item.SegmentID] || original != item.SpanRangeReference || item.FirstOrdinal < 0 || item.LastOrdinal < item.FirstOrdinal {
			rows.Close()
			return nil, ErrStructuredEvidenceChanged
		}
		seen[item.SegmentID] = true
		result = append(result, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if len(result) != len(refs) {
		return nil, ErrStructuredEvidenceChanged
	}
	return result, nil
}
