package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// Conservative INTERNAL whole-window row ceiling, not a profiled release
// budget. A caller must subtract each document's returned rows before reading
// the next document; a partial sample is never a complete rank witness.
const maxClassifiedWindowRankRows = 4096

// Person-only candidate diagnostics: these fixed markers never include a
// document, Person, label, SQL value, or source content. Original-rank callers
// retain their existing error identity and behavior.
var ErrPersonRankUnavailable = errors.New("current candidate rank unavailable")
var ErrPersonRankUnknown = errors.New("current candidate rank status unknown")
var ErrPersonRankCountMismatch = errors.New("current candidate rank count mismatch")
var ErrPersonRankRowsInvalid = errors.New("current candidate rank rows invalid")

func rankStateChanged(personDiagnostics bool, detail error) error {
	if personDiagnostics {
		return errors.Join(ErrStructuredEvidenceChanged, detail)
	}
	return ErrStructuredEvidenceChanged
}

// loadCompleteRankStatesTx refuses a partial order when any selected document
// exceeds the remaining whole-window work budget. Its caller still must prove
// that this transaction selected the original ranked order; collecting current
// states later cannot retrospectively authorize an old cursor.
func loadCompleteRankStatesTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, sources []ClassifiedSegment, budget int) ([]classifiedRankState, error) {
	if tx == nil || owner == uuid.Nil || len(sources) == 0 || len(sources) > MaxStructuredDocuments ||
		budget < 1 || budget > maxClassifiedWindowRankRows {
		return nil, ErrInvalidCandidate
	}
	seen := make(map[uuid.UUID]bool, len(sources))
	states := make([]classifiedRankState, 0, len(sources))
	for _, source := range sources {
		if source.DocumentID == uuid.Nil || seen[source.DocumentID] {
			return nil, ErrInvalidCandidate
		}
		seen[source.DocumentID] = true
		if budget == 0 {
			return nil, ErrStructuredEvidenceChanged
		}
		state, err := loadCurrentCompleteRankStateTx(ctx, tx, owner, source, budget)
		if err != nil {
			return nil, err
		}
		budget -= len(state.Rows)
		states = append(states, state)
	}
	return states, nil
}

// loadCurrentCompleteRankStateTx reads ALL rows of one currently accessible,
// complete classified run in a caller-owned repeatable-read transaction. The
// expected source must come from the original checked ranking selection.
// This reader alone does NOT prove that selection happened in this snapshot,
// provide the plan mapping, persist a witness, or authorize a cursor page.
func loadCurrentCompleteRankStateTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, source ClassifiedSegment, remaining int) (classifiedRankState, error) {
	if source.SegmentID == uuid.Nil || source.SegmentationRunID == uuid.Nil || source.ClassificationRunID == uuid.Nil {
		return classifiedRankState{}, ErrInvalidCandidate
	}
	return loadCompleteRankStateCoreTx(ctx, tx, owner, source, remaining, true, false)
}

// Only the original-ranking candidate source may omit the selected segment:
// it chooses that segment from the complete run in this very transaction.
func loadCompleteCandidateRankStateTx(ctx context.Context, tx pgx.Tx, owner, document uuid.UUID, remaining int) (classifiedRankState, error) {
	return loadCompleteRankStateCoreTx(ctx, tx, owner, ClassifiedSegment{DocumentID: document}, remaining, false, false)
}

// Only the Person-plus-label reader requests subreasons. Taxonomy and saved
// original-rank readers retain their exact existing error identity.
func loadPersonCandidateRankStateTx(ctx context.Context, tx pgx.Tx, owner, document uuid.UUID, remaining int) (classifiedRankState, error) {
	return loadCompleteRankStateCoreTx(ctx, tx, owner, ClassifiedSegment{DocumentID: document}, remaining, false, true)
}

func loadCompleteRankStateCoreTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, source ClassifiedSegment, remaining int, selectedRequired, personDiagnostics bool) (classifiedRankState, error) {
	if tx == nil || owner == uuid.Nil || source.DocumentID == uuid.Nil || remaining < 1 || remaining > maxClassifiedWindowRankRows {
		return classifiedRankState{}, ErrInvalidCandidate
	}
	var isolation string
	if err := tx.QueryRow(ctx, `SHOW transaction_isolation`).Scan(&isolation); err != nil {
		return classifiedRankState{}, diagnostics.At(err)
	}
	if isolation != "repeatable read" && isolation != "serializable" {
		return classifiedRankState{}, ErrInvalidCandidate
	}
	var runID, segmentationID uuid.UUID
	var stateStatus, emotionTaxonomy, themeTaxonomy, configuration string
	var count, segmentationCount int
	err := tx.QueryRow(ctx, classificationStatusRelation+`
 SELECT status_relation.classification_run_id,status_relation.segmentation_run_id,status_relation.status,
   run.expected_segment_count,segmentation.expected_segment_count,run.emotion_taxonomy_version,
   run.theme_taxonomy_version,run.configuration_version
 FROM status_relation JOIN classification_runs run ON run.id=status_relation.classification_run_id
 JOIN segmentation_runs segmentation ON segmentation.id=status_relation.segmentation_run_id
 WHERE status_relation.id=ANY($2::uuid[]) ORDER BY status_relation.id LIMIT $8`, owner, []uuid.UUID{source.DocumentID}, false, []string{}, false, []string{}, false,
		MaxStructuredDocuments, false, nil, nil, false).Scan(&runID, &segmentationID, &stateStatus, &count, &segmentationCount,
		&emotionTaxonomy, &themeTaxonomy, &configuration)
	if err == pgx.ErrNoRows {
		return classifiedRankState{}, rankStateChanged(personDiagnostics, ErrPersonRankUnavailable)
	}
	if err != nil {
		return classifiedRankState{}, diagnostics.At(err)
	}
	if selectedRequired && (runID != source.ClassificationRunID || segmentationID != source.SegmentationRunID) {
		return classifiedRankState{}, ErrStructuredEvidenceChanged
	}
	if stateStatus != "matched" && stateStatus != "not_matched" {
		return classifiedRankState{}, rankStateChanged(personDiagnostics, ErrPersonRankUnknown)
	}
	if count < 1 || count != segmentationCount {
		return classifiedRankState{}, rankStateChanged(personDiagnostics, ErrPersonRankCountMismatch)
	}
	if count > maxClassifiedWindowRunSegments || count > remaining {
		return classifiedRankState{}, errors.Join(ErrStructuredEvidenceChanged, ErrAutomaticCriteriaUnserved)
	}
	state := classifiedRankState{DocumentID: source.DocumentID, SegmentationRunID: segmentationID,
		ClassificationRunID: runID, SegmentationCount: segmentationCount, ClassificationCount: count,
		EmotionTaxonomy: emotionTaxonomy, ThemeTaxonomy: themeTaxonomy, Configuration: configuration,
		Rows: make([]classifiedRankRow, 0, count)}
	rows, err := tx.Query(ctx, `SELECT seg.id,sc.id,sc.content_sha256,sc.base_emotions,sc.secondary_emotion,sc.themes
 FROM document_segments seg JOIN segment_classifications sc ON sc.segment_id=seg.id AND sc.classification_run_id=$1
 WHERE seg.segmentation_run_id=$2 ORDER BY seg.id LIMIT $3`, runID, segmentationID, count+1)
	if err != nil {
		return classifiedRankState{}, diagnostics.At(err)
	}
	for rows.Next() {
		var row classifiedRankRow
		var bases, themes []byte
		if err = rows.Scan(&row.SegmentID, &row.ClassificationID, &row.ContentSHA256, &bases, &row.SecondaryEmotion, &themes); err != nil {
			break
		}
		if !bytes.HasPrefix(bases, []byte("[")) || !bytes.HasPrefix(themes, []byte("[")) ||
			json.Unmarshal(bases, &row.BaseEmotions) != nil || json.Unmarshal(themes, &row.Themes) != nil {
			err = rankStateChanged(personDiagnostics, ErrPersonRankRowsInvalid)
			break
		}
		state.Rows = append(state.Rows, row)
		if len(state.Rows) > count {
			err = rankStateChanged(personDiagnostics, ErrPersonRankRowsInvalid)
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if errors.Is(err, ErrStructuredEvidenceChanged) {
			return classifiedRankState{}, err
		}
		return classifiedRankState{}, diagnostics.At(err)
	}
	if len(state.Rows) != count {
		return classifiedRankState{}, rankStateChanged(personDiagnostics, ErrPersonRankRowsInvalid)
	}
	if selectedRequired {
		selectedFound := false
		for _, row := range state.Rows {
			selectedFound = selectedFound || row.SegmentID == source.SegmentID
		}
		if !selectedFound {
			return classifiedRankState{}, ErrStructuredEvidenceChanged
		}
	}
	return state, nil
}
