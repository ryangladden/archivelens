package discovery

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

const MaxStructuredSnippetRunes = 240
const maxStructuredPassageBytes = 262144

// StructuredPassageText is an INTERNAL normalized segment excerpt. The page
// numbers are actual links from spans in this segment's current transcription,
// never a model-supplied page or a guessed continuous page range.
type StructuredPassageText struct {
	DocumentID   uuid.UUID
	SegmentID    uuid.UUID
	Snippet      string
	Pages        []int
	PagesLimited bool
	// In-process witness for the *whole* segment, including text beyond the
	// displayed snippet. Never serialize or persist this unkeyed digest.
	contentDigest [32]byte
}

type StructuredPassageTextStore interface {
	LoadStructuredPassageTexts(context.Context, uuid.UUID, []ClassifiedSegment) ([]StructuredPassageText, error)
}

type PostgresStructuredPassageText struct{ DB *pgxpool.Pool }

func boundedStructuredSnippet(content string) string {
	content = strings.TrimSpace(content)
	if utf8.RuneCountInString(content) <= MaxStructuredSnippetRunes {
		return content
	}
	runes := []rune(content)
	return strings.TrimSpace(string(runes[:MaxStructuredSnippetRunes])) + "…"
}

// Permission and latest-version joins are repeated here; a previously checked
// window does not authorize dereferencing a stale or revoked segment. This
// reader returns nothing unless every requested reference remains current.
func (s PostgresStructuredPassageText) LoadStructuredPassageTexts(ctx context.Context, user uuid.UUID, segments []ClassifiedSegment) ([]StructuredPassageText, error) {
	ids, expected, err := validateStructuredPassageReferences(user, segments)
	if err != nil {
		return nil, err
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	return loadStructuredPassageTexts(ctx, s.DB, user, segments, ids, expected)
}

// LoadStructuredPassageTextsTx must share the caller's authorization snapshot.
// Saved run/span IDs can identify a source, but do not prove the earlier
// checked taxonomy, full text or citations. Do not pass invented references
// or use this method as a public cursor reader.
func LoadStructuredPassageTextsTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, segments []ClassifiedSegment) ([]StructuredPassageText, error) {
	ids, expected, err := validateStructuredPassageReferences(user, segments)
	if err != nil {
		return nil, err
	}
	if tx == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	return loadStructuredPassageTexts(ctx, tx, user, segments, ids, expected)
}

// LoadSavedClassifiedExcerptTx reconstructs ONLY the saved classified source
// IDs and checks that the selected segment, current run, and document access
// still agree in the caller's transaction. The current excerpt is NOT evidence
// that an earlier rank, taxonomy, content or citation is unchanged: without a
// separately checked prior witness it must never be used as a cursor result.
func LoadSavedClassifiedExcerptTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, saved automaticWindowItemRef) (StructuredPassageText, error) {
	if saved.excerptStatus != "checked_classification" || saved.documentID == uuid.Nil || saved.bestSegmentID == uuid.Nil || !saved.classifiedSource.complete() {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	source := ClassifiedSegment{DocumentID: saved.documentID, SegmentID: saved.bestSegmentID,
		ClassificationRunID: saved.classifiedSource.classificationRunID, SegmentationRunID: saved.classifiedSource.segmentationRunID,
		FirstSpanID: saved.classifiedSource.firstSpanID, LastSpanID: saved.classifiedSource.lastSpanID}
	current, err := LoadStructuredPassageTextsTx(ctx, tx, user, []ClassifiedSegment{source})
	if err != nil {
		return StructuredPassageText{}, err
	}
	return current[0], nil
}

// RecheckSavedClassifiedExcerptWitnessTx compares the saved keyed full-content
// and complete (<=500-page) citation witness in the caller's authorization
// snapshot. It does NOT establish classification-run completeness, checked
// taxonomy labels, rank, or a deliverable result. Do not call it alone from
// an HTTP cursor handler.
func RecheckSavedClassifiedExcerptWitnessTx(ctx context.Context, tx pgx.Tx, user, windowID uuid.UUID, ordinal int, key []byte, saved automaticWindowItemRef) (StructuredPassageText, error) {
	if saved.classifiedFingerprint == ([32]byte{}) {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	current, err := LoadSavedClassifiedExcerptTx(ctx, tx, user, saved)
	if err != nil {
		return StructuredPassageText{}, err
	}
	witness, err := excerptWitness(current)
	if err != nil {
		return StructuredPassageText{}, err
	}
	fingerprint, err := keyedClassifiedExcerptFingerprint(key, user, windowID, ordinal, saved, witness)
	if err != nil {
		return StructuredPassageText{}, err
	}
	if subtle.ConstantTimeCompare(fingerprint[:], saved.classifiedFingerprint[:]) != 1 {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	return current, nil
}

// RecheckSelectedClassifiedExcerptTx binds an already-checked in-process
// classification source to the SAVED selected document/segment ID before the
// transaction rechecks the current excerpt and citations. Metadata and
// taxonomy criteria still need their own checks in this same transaction.
// The saved run/span IDs do not contain the earlier snippet/content/page
// witness or complete classification evidence required for a cursor read.
func RecheckSelectedClassifiedExcerptTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, saved automaticWindowItemRef, source ClassifiedSegment, earlier StructuredPassageText) (StructuredPassageText, error) {
	if saved.excerptStatus != "checked_classification" || saved.documentID == uuid.Nil || saved.bestSegmentID == uuid.Nil || !saved.classifiedSource.complete() ||
		source.DocumentID != saved.documentID || source.SegmentID != saved.bestSegmentID ||
		source.ClassificationRunID != saved.classifiedSource.classificationRunID || source.SegmentationRunID != saved.classifiedSource.segmentationRunID ||
		source.FirstSpanID != saved.classifiedSource.firstSpanID || source.LastSpanID != saved.classifiedSource.lastSpanID ||
		earlier.DocumentID != saved.documentID || earlier.SegmentID != saved.bestSegmentID {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	current, err := RecheckStructuredPassageTextsTx(ctx, tx, user, []ClassifiedSegment{source}, []StructuredPassageText{earlier})
	if err != nil {
		return StructuredPassageText{}, err
	}
	return current[0], nil
}

// RecheckStructuredPassageTextsTx refuses changed full segment content,
// displayed linked pages or page-limit status within the caller's consistent
// permission/evidence read. Unshown links past the citation limit do not
// have a full-set witness here. Earlier values
// must come from a separately checked in-process handoff, never client input.
// This does not prove taxonomy criteria, selected People, or an old cursor rank.
func RecheckStructuredPassageTextsTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, refs []ClassifiedSegment, earlier []StructuredPassageText) ([]StructuredPassageText, error) {
	if err := validateStructuredPassageTexts(refs, earlier); err != nil {
		return nil, err
	}
	current, err := LoadStructuredPassageTextsTx(ctx, tx, user, refs)
	if err != nil {
		return nil, err
	}
	if err := validateStructuredPassageTexts(refs, current); err != nil || !reflect.DeepEqual(current, earlier) {
		return nil, ErrStructuredEvidenceChanged
	}
	return current, nil
}

type structuredPassageQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func validateStructuredPassageReferences(user uuid.UUID, segments []ClassifiedSegment) ([]uuid.UUID, map[uuid.UUID]ClassifiedSegment, error) {
	if user == uuid.Nil || len(segments) == 0 || len(segments) > MaxStructuredDocuments*maxClassifiedSegmentsPerDocument {
		return nil, nil, ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, 0, len(segments))
	expected := map[uuid.UUID]ClassifiedSegment{}
	for _, segment := range segments {
		if segment.DocumentID == uuid.Nil || segment.SegmentID == uuid.Nil || segment.ClassificationRunID == uuid.Nil || segment.SegmentationRunID == uuid.Nil || segment.FirstSpanID == uuid.Nil || segment.LastSpanID == uuid.Nil || expected[segment.SegmentID].SegmentID != uuid.Nil {
			return nil, nil, ErrInvalidCandidate
		}
		expected[segment.SegmentID] = segment
		ids = append(ids, segment.SegmentID)
	}
	return ids, expected, nil
}

func loadStructuredPassageTexts(ctx context.Context, reader structuredPassageQuerier, user uuid.UUID, segments []ClassifiedSegment, ids []uuid.UUID, expected map[uuid.UUID]ClassifiedSegment) ([]StructuredPassageText, error) {
	rows, err := reader.Query(ctx, `WITH wanted AS (SELECT segment_id,position FROM unnest($2::uuid[]) WITH ORDINALITY AS selected(segment_id,position))
      SELECT wanted.segment_id,d.id,seg.content,seg.segmentation_run_id,c.id,seg.first_span_id,seg.last_span_id,
        ARRAY(SELECT number FROM (
          SELECT DISTINCT p.page_number AS number
          FROM document_spans span
          JOIN page_spans link ON link.span_id=span.id
          JOIN pages p ON p.id=link.page_id AND p.document_id=d.id
          WHERE span.transcription_version_id=t.id
            AND (span.reading_order,span.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal)
              AND (last_span.reading_order,last_span.ordinal)
          ORDER BY number LIMIT $3
        ) linked) AS pages
      FROM wanted JOIN document_segments seg ON seg.id=wanted.segment_id
      JOIN segmentation_runs s ON s.id=seg.segmentation_run_id AND s.status='succeeded'
      JOIN documents d ON d.id=s.document_id AND d.upload_state='uploaded' AND d.medium='visual'
      JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
      JOIN normalization_versions n ON n.id=s.normalization_version_id AND n.document_id=d.id AND n.status='succeeded'
      JOIN transcription_versions t ON t.id=n.transcription_version_id AND t.document_id=d.id AND t.status='succeeded'
      JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=t.id
      JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=t.id
        AND (first_span.reading_order,first_span.ordinal)<=(last_span.reading_order,last_span.ordinal)
      JOIN classification_runs c ON c.segmentation_run_id=s.id AND c.document_id=d.id AND c.status='succeeded'
        AND c.emotion_taxonomy_version='emotions-v2' AND c.theme_taxonomy_version IN ('themes-v2','themes-v3')
      JOIN segment_classifications sc ON sc.classification_run_id=c.id AND sc.segment_id=seg.id
        AND sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
      WHERE s.id=(SELECT id FROM segmentation_runs WHERE document_id=d.id AND status='succeeded' AND normalization_version_id=n.id ORDER BY updated_at DESC,id DESC LIMIT 1)
        AND n.id=(SELECT id FROM normalization_versions WHERE document_id=d.id AND status='succeeded' AND transcription_version_id=t.id ORDER BY updated_at DESC,id DESC LIMIT 1)
        AND t.id=(SELECT id FROM transcription_versions WHERE document_id=d.id AND status='succeeded' ORDER BY updated_at DESC,id DESC LIMIT 1)
        AND c.id=(SELECT id FROM classification_runs WHERE document_id=d.id AND segmentation_run_id=s.id AND status='succeeded' ORDER BY updated_at DESC,id DESC LIMIT 1)
        AND octet_length(seg.content)<=$4
      ORDER BY wanted.position`, user, ids, MaxMatchingPages+1, maxStructuredPassageBytes)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := make([]StructuredPassageText, 0, len(segments))
	seen := map[uuid.UUID]bool{}
	for rows.Next() {
		var segmentID, docID, segRun, classRun, first, last uuid.UUID
		var content string
		var numbers []int32
		if err := rows.Scan(&segmentID, &docID, &content, &segRun, &classRun, &first, &last, &numbers); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		original, ok := expected[segmentID]
		if !ok || seen[segmentID] || original.DocumentID != docID || original.SegmentationRunID != segRun || original.ClassificationRunID != classRun || original.FirstSpanID != first || original.LastSpanID != last || !utf8.ValidString(content) {
			rows.Close()
			return nil, ErrStructuredEvidenceChanged
		}
		seen[segmentID] = true
		item, textErr := classifiedPassageFromContent(docID, segmentID, content, numbers)
		if textErr != nil {
			rows.Close()
			return nil, textErr
		}
		result = append(result, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if len(result) != len(segments) {
		return nil, ErrStructuredEvidenceChanged
	}
	return result, nil
}

// Shared by the passage reader and the single-statement creation proof. Only
// actual page links are retained; a capped list cannot yield a full witness.
func classifiedPassageFromContent(docID, segmentID uuid.UUID, content string, numbers []int32) (StructuredPassageText, error) {
	if !utf8.ValidString(content) || len(content) > maxStructuredPassageBytes {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	item := StructuredPassageText{DocumentID: docID, SegmentID: segmentID, Snippet: boundedStructuredSnippet(content), Pages: []int{}, PagesLimited: len(numbers) > MaxMatchingPages,
		contentDigest: sha256.Sum256([]byte(content))}
	for index, number := range numbers {
		if index >= MaxMatchingPages {
			break
		}
		if number < 1 || index > 0 && number <= numbers[index-1] {
			return StructuredPassageText{}, ErrStructuredEvidenceChanged
		}
		item.Pages = append(item.Pages, int(number))
	}
	if item.Snippet == "" {
		return StructuredPassageText{}, ErrStructuredEvidenceChanged
	}
	return item, nil
}
