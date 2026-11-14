package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// originalTaxonomyDisplay is a PRIVATE, in-memory snapshot, not an HTTP card.
// Never persist its metadata or excerpts with a result-window reference.
type originalTaxonomyDisplay struct {
	items    []originalCheckedTaxonomyItem
	metadata []StructuredEvidence
	excerpts []StructuredPassageText
}

// loadOriginalTaxonomyDisplayTx rechecks ALL ranked ordinals' current
// permission, visual/upload status, selected run/source/span IDs and actual
// excerpt citations in the SAME transaction that selected their original
// taxonomy order. The caller must use the exact ranked slice returned by
// rankOriginalTaxonomyOnlyTx in this transaction. This does not persist 000037,
// establish a response-write grant, or make a current-state recheck into an
// earlier original rank.
func loadOriginalTaxonomyDisplayTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, ranks []originalTaxonomyRank) (originalTaxonomyDisplay, error) {
	if tx == nil || owner == uuid.Nil || len(ranks) == 0 || len(ranks) > MaxStructuredDocuments {
		return originalTaxonomyDisplay{}, ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, len(ranks))
	segments := make([]uuid.UUID, len(ranks))
	runs := make([]uuid.UUID, len(ranks))
	seen := make(map[uuid.UUID]bool, len(ranks))
	for i, rank := range ranks {
		if rank.documentID == uuid.Nil || rank.selectedSegmentID == uuid.Nil || seen[rank.documentID] ||
			rank.classificationRunID == uuid.Nil || rank.segmentationRunID == uuid.Nil || rank.fingerprint == ([32]byte{}) {
			return originalTaxonomyDisplay{}, ErrStructuredEvidenceChanged
		}
		seen[rank.documentID] = true
		ids[i], segments[i], runs[i] = rank.documentID, rank.selectedSegmentID, rank.classificationRunID
	}
	rows, err := tx.Query(ctx, `WITH wanted AS (
  SELECT document_id,segment_id,run_id,position FROM unnest($2::uuid[],$3::uuid[],$4::uuid[]) WITH ORDINALITY AS input(document_id,segment_id,run_id,position)
) SELECT wanted.position,d.id,d.title,d.document_type,d.document_date,coalesce(d.document_date_precision,''),d.updated_at,
 seg.id,seg.segmentation_run_id,seg.first_span_id,seg.last_span_id,c.id
 FROM wanted JOIN documents d ON d.id=wanted.document_id AND d.upload_state='uploaded' AND d.medium='visual'
 JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
 JOIN document_segments seg ON seg.id=wanted.segment_id
 JOIN segmentation_runs s ON s.id=seg.segmentation_run_id AND s.document_id=d.id AND s.status='succeeded'
 JOIN classification_runs c ON c.id=wanted.run_id AND c.segmentation_run_id=s.id AND c.document_id=d.id AND c.status='succeeded'
 WHERE seg.id=wanted.segment_id ORDER BY wanted.position`, owner, ids, segments, runs)
	if err != nil {
		return originalTaxonomyDisplay{}, diagnostics.At(err)
	}
	metadata := make([]StructuredEvidence, 0, len(ranks))
	sources := make([]ClassifiedSegment, 0, len(ranks))
	for rows.Next() {
		var position int64
		var doc StructuredEvidence
		var source ClassifiedSegment
		if err = rows.Scan(&position, &doc.DocumentID, &doc.Title, &doc.DocumentType, &doc.DocumentDate,
			&doc.DatePrecision, &doc.UpdatedAt, &source.SegmentID, &source.SegmentationRunID,
			&source.FirstSpanID, &source.LastSpanID, &source.ClassificationRunID); err != nil {
			break
		}
		if position != int64(len(metadata)+1) || len(metadata) >= len(ranks) ||
			doc.DocumentID != ranks[len(metadata)].documentID ||
			source.SegmentID != ranks[len(metadata)].selectedSegmentID ||
			source.SegmentationRunID != ranks[len(metadata)].segmentationRunID ||
			source.ClassificationRunID != ranks[len(metadata)].classificationRunID {
			err = ErrStructuredEvidenceChanged
			break
		}
		source.DocumentID = doc.DocumentID
		metadata, sources = append(metadata, doc), append(sources, source)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if err == ErrStructuredEvidenceChanged {
			return originalTaxonomyDisplay{}, err
		}
		return originalTaxonomyDisplay{}, diagnostics.At(err)
	}
	if len(metadata) != len(ranks) {
		return originalTaxonomyDisplay{}, ErrStructuredEvidenceChanged
	}
	excerpts, err := LoadStructuredPassageTextsTx(ctx, tx, owner, sources)
	if err != nil {
		return originalTaxonomyDisplay{}, err
	}
	for _, excerpt := range excerpts {
		if excerpt.PagesLimited {
			return originalTaxonomyDisplay{}, errors.Join(ErrStructuredEvidenceChanged, ErrAutomaticCriteriaUnserved)
		}
	}
	items, err := bindOriginalTaxonomyEvidence(owner, ranks, metadata, sources, excerpts)
	if err != nil {
		return originalTaxonomyDisplay{}, err
	}
	return originalTaxonomyDisplay{items: items, metadata: metadata, excerpts: excerpts}, nil
}
