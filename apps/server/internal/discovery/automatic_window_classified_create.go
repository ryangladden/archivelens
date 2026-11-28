package discovery

import (
	"context"
	"crypto/subtle"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// Conservative internal work bound, not a profiled archive-size promise.
// A larger run cannot acquire a classified continuation from this path.
const maxClassifiedWindowRunSegments = 512

// createCheckedClassifiedExcerptWindow is INTERNAL groundwork. One SELECT in
// the creation transaction checks the entire bounded order's permission,
// metadata and saved selected excerpt sources/witnesses against the SAME
// read-committed statement snapshot before the insert and eviction commit.
// It does not prove complete-run taxonomy, the original rank or an HTTP page.
func (s PostgresAutomaticWindows) createCheckedClassifiedExcerptWindow(ctx context.Context, refs automaticWindowReferences, plan AutomaticCriteriaPlan, pageSize int) (string, error) {
	if plan.ScopeLimited || len(plan.Unserved) != 0 || len(plan.People) != 0 || plan.SemanticQuery != "" || plan.Date != nil ||
		refs.personDependent || refs.semanticStatus != "not_requested" || refs.structuredStatus != "ok" ||
		refs.candidateLimited || refs.semanticApproximate || !refs.taxonomyDependent ||
		len(plan.Emotions)+len(plan.Themes) == 0 {
		return "", ErrAutomaticCriteriaUnserved
	}
	hasClassified := false
	for _, ref := range refs.items {
		if ref.excerptStatus == "checked_classification" {
			hasClassified = true
		} else if ref.excerptStatus != "metadata_only" {
			return "", ErrAutomaticCriteriaUnserved
		}
	}
	if !hasClassified {
		return "", ErrAutomaticCriteriaUnserved
	}
	return s.create(ctx, refs, plan, pageSize, func(ctx context.Context, tx pgx.Tx) error {
		ids := make([]uuid.UUID, len(refs.items))
		segments := make([]uuid.UUID, len(refs.items))
		for ordinal, ref := range refs.items {
			ids[ordinal] = ref.documentID
			if ref.excerptStatus == "checked_classification" {
				segments[ordinal] = ref.bestSegmentID
			}
		}
		rows, err := tx.Query(ctx, `WITH wanted AS (
  SELECT document_id,segment_id,position FROM unnest($2::uuid[],$3::uuid[]) WITH ORDINALITY AS input(document_id,segment_id,position)
) SELECT wanted.position,d.id,d.title,d.document_type,d.document_date,coalesce(d.document_date_precision,''),d.updated_at,
  passage.segment_id,passage.content,passage.segmentation_run_id,passage.classification_run_id,
  passage.first_span_id,passage.last_span_id,passage.pages
FROM wanted JOIN documents d ON d.id=wanted.document_id AND d.upload_state='uploaded' AND d.medium='visual'
JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
LEFT JOIN LATERAL (
  SELECT seg.id AS segment_id,seg.content,seg.segmentation_run_id,c.id AS classification_run_id,
    seg.first_span_id,seg.last_span_id,
    ARRAY(SELECT number FROM (
      SELECT DISTINCT p.page_number AS number FROM document_spans span
      JOIN page_spans link ON link.span_id=span.id
      JOIN pages p ON p.id=link.page_id AND p.document_id=d.id
      WHERE span.transcription_version_id=t.id AND span.ordinal>=first_span.ordinal AND span.ordinal<=last_span.ordinal
      ORDER BY number LIMIT $4
    ) linked) AS pages
  FROM document_segments seg
  JOIN segmentation_runs s ON s.id=seg.segmentation_run_id AND s.document_id=d.id AND s.status='succeeded'
  JOIN normalization_versions n ON n.id=s.normalization_version_id AND n.document_id=d.id AND n.status='succeeded'
  JOIN transcription_versions t ON t.id=n.transcription_version_id AND t.document_id=d.id AND t.status='succeeded'
  JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=t.id
  JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=t.id AND first_span.ordinal<=last_span.ordinal
  JOIN classification_runs c ON c.segmentation_run_id=s.id AND c.document_id=d.id AND c.status='succeeded'
    AND c.emotion_taxonomy_version='emotions-v2' AND c.theme_taxonomy_version IN ('themes-v2','themes-v3')
    AND c.expected_segment_count BETWEEN 1 AND $6 AND s.expected_segment_count=c.expected_segment_count
    AND (SELECT count(*) FROM document_segments all_seg WHERE all_seg.segmentation_run_id=s.id)=c.expected_segment_count
    AND (SELECT count(*) FROM segment_classifications all_sc WHERE all_sc.classification_run_id=c.id)=c.expected_segment_count
    AND (SELECT count(DISTINCT all_seg.id) FROM document_segments all_seg
      JOIN segment_classifications all_sc ON all_sc.segment_id=all_seg.id AND all_sc.classification_run_id=c.id
        AND all_sc.content_sha256=encode(sha256(convert_to(all_seg.content,'UTF8')),'hex')
      WHERE all_seg.segmentation_run_id=s.id)=c.expected_segment_count
  JOIN segment_classifications sc ON sc.classification_run_id=c.id AND sc.segment_id=seg.id
    AND sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
  WHERE seg.id=wanted.segment_id AND octet_length(seg.content)<=$5
    AND t.id=(SELECT id FROM transcription_versions WHERE document_id=d.id AND status='succeeded' ORDER BY updated_at DESC,id DESC LIMIT 1)
    AND n.id=(SELECT id FROM normalization_versions WHERE document_id=d.id AND status='succeeded' AND transcription_version_id=t.id ORDER BY updated_at DESC,id DESC LIMIT 1)
    AND s.id=(SELECT id FROM segmentation_runs WHERE document_id=d.id AND status='succeeded' AND normalization_version_id=n.id ORDER BY updated_at DESC,id DESC LIMIT 1)
    AND c.id=(SELECT id FROM classification_runs WHERE document_id=d.id AND segmentation_run_id=s.id AND status='succeeded' ORDER BY updated_at DESC,id DESC LIMIT 1)
) passage ON true ORDER BY wanted.position`, refs.owner, ids, segments, MaxMatchingPages+1, maxStructuredPassageBytes, maxClassifiedWindowRunSegments)
		if err != nil {
			return diagnostics.At(err)
		}
		count := 0
		for rows.Next() {
			var ordinal int64
			var doc StructuredEvidence
			var segID, segRun, classRun, first, last *uuid.UUID
			var content *string
			var numbers []int32
			if err = rows.Scan(&ordinal, &doc.DocumentID, &doc.Title, &doc.DocumentType, &doc.DocumentDate, &doc.DatePrecision, &doc.UpdatedAt,
				&segID, &content, &segRun, &classRun, &first, &last, &numbers); err != nil {
				break
			}
			if ordinal != int64(count+1) || count >= len(refs.items) || doc.DocumentID != refs.items[count].documentID {
				err = ErrStructuredEvidenceChanged
				break
			}
			ref := refs.items[count]
			count++
			if !doc.UpdatedAt.Equal(ref.documentRevision) || metadataSnapshotDigest(doc) != ref.metadataDigest {
				err = ErrStructuredEvidenceChanged
				break
			}
			if len(plan.DocumentTypes) > 0 {
				found := false
				for _, kind := range plan.DocumentTypes {
					found = found || kind == doc.DocumentType
				}
				if !found {
					err = ErrStructuredEvidenceChanged
					break
				}
			}
			if ref.excerptStatus == "metadata_only" {
				if segID != nil || content != nil {
					err = ErrStructuredEvidenceChanged
					break
				}
				continue
			}
			if segID == nil || content == nil || segRun == nil || classRun == nil || first == nil || last == nil ||
				*segID != ref.bestSegmentID || *segRun != ref.classifiedSource.segmentationRunID ||
				*classRun != ref.classifiedSource.classificationRunID || *first != ref.classifiedSource.firstSpanID || *last != ref.classifiedSource.lastSpanID {
				err = ErrStructuredEvidenceChanged
				break
			}
			text, textErr := classifiedPassageFromContent(doc.DocumentID, *segID, *content, numbers)
			if textErr != nil {
				err = textErr
				break
			}
			witness, witnessErr := excerptWitness(text)
			if witnessErr != nil {
				err = witnessErr
				break
			}
			if subtle.ConstantTimeCompare(witness.contentDigest[:], ref.classifiedWitness.contentDigest[:]) != 1 ||
				subtle.ConstantTimeCompare(witness.pagesDigest[:], ref.classifiedWitness.pagesDigest[:]) != 1 {
				err = ErrStructuredEvidenceChanged
				break
			}
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			if errors.Is(err, ErrStructuredEvidenceChanged) {
				return err
			}
			return diagnostics.At(err)
		}
		if count != len(refs.items) {
			return ErrStructuredEvidenceChanged
		}
		return nil
	})
}
