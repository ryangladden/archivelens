package discovery

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// These stage markers distinguish safe operational diagnostics without logging
// the selected Person, label, document, passage, or source URL.
var ErrPersonClassificationEvidence = errors.New("Person candidate classification evidence incomplete")
var ErrPersonLabelSupportUnavailable = errors.New("Person selected label support unavailable")
var ErrPersonPassageEvidence = errors.New("Person selected passage evidence incomplete")

// The caller has already checked the complete permitted Person set, its roles,
// title and access in THIS repeatable-read transaction. Every candidate's
// current complete classification is inspected before limiting response cards.
func checkedPersonExactLabelTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, candidates []PersonLead, label PersonExactLabel) ([]PersonLead, error) {
	if tx == nil || owner == uuid.Nil || len(candidates) > personWorkLimit || len(candidates) == 0 {
		if len(candidates) == 0 {
			return []PersonLead{}, nil
		}
		return nil, ErrInvalidCandidate
	}
	criterion := taxonomyCursorCriterion{Kind: ScoreEmotion, Label: label.Label, Match: "exact"}
	emotions, themes := []AutomaticTaxonomyCriterion{}, []AutomaticTaxonomyCriterion{}
	switch label.Kind {
	case "emotion":
		emotions = []AutomaticTaxonomyCriterion{{Label: label.Label, Match: "exact"}}
	case "theme":
		criterion.Kind = ScoreTheme
		themes = []AutomaticTaxonomyCriterion{{Label: label.Label, Match: "exact"}}
	default:
		return nil, ErrPersonSearchUnsupported
	}
	remaining := maxClassifiedWindowRankRows
	selected := make([]ClassifiedSegment, 0, len(candidates))
	matched := make([]PersonLead, 0, len(candidates))
	for _, candidate := range candidates {
		if remaining == 0 {
			return nil, ErrPersonSearchLimit
		}
		state, err := loadPersonCandidateRankStateTx(ctx, tx, owner, candidate.DocumentID, remaining)
		if errors.Is(err, ErrAutomaticCriteriaUnserved) {
			// The complete-run reader uses a joined evidence error for its row cap.
			return nil, ErrPersonSearchLimit
		}
		if errors.Is(err, ErrStructuredEvidenceChanged) {
			return nil, errors.Join(err, ErrPersonClassificationEvidence)
		}
		if err != nil {
			return nil, err
		}
		remaining -= len(state.Rows)
		// A complete current nonmatch is distinct from unknown/stale coverage.
		hasLabel := false
		for _, row := range state.Rows {
			if criterion.Kind == ScoreEmotion {
				for _, value := range row.BaseEmotions {
					hasLabel = hasLabel || value == label.Label
				}
				hasLabel = hasLabel || row.SecondaryEmotion == label.Label
			} else {
				for _, value := range row.Themes {
					hasLabel = hasLabel || value == label.Label
				}
			}
		}
		if !hasLabel {
			continue
		}
		winner, err := selectCompleteTaxonomyWinner(state, emotions, themes)
		if err != nil {
			return nil, err
		}
		if _, err = winningTaxonomySupport(state, winner.id, []taxonomyCursorCriterion{criterion}); err != nil {
			if errors.Is(err, ErrStructuredEvidenceChanged) {
				return nil, errors.Join(err, ErrPersonClassificationEvidence, ErrPersonLabelSupportUnavailable)
			}
			return nil, err
		}
		source := ClassifiedSegment{DocumentID: candidate.DocumentID, SegmentID: winner.id, ClassificationRunID: state.ClassificationRunID, SegmentationRunID: state.SegmentationRunID}
		err = tx.QueryRow(ctx, `SELECT first_span_id,last_span_id FROM document_segments WHERE id=$1 AND segmentation_run_id=$2`, winner.id, state.SegmentationRunID).Scan(&source.FirstSpanID, &source.LastSpanID)
		if err == pgx.ErrNoRows {
			return nil, errors.Join(ErrStructuredEvidenceChanged, ErrPersonPassageEvidence)
		}
		if err != nil {
			return nil, diagnostics.At(err)
		}
		if criterion.Kind == ScoreEmotion {
			source.Emotions = []string{label.Label}
		} else {
			source.Themes = []string{label.Label}
		}
		matched = append(matched, candidate)
		selected = append(selected, source)
	}
	if len(selected) == 0 {
		return []PersonLead{}, nil
	}
	excerpts, err := LoadStructuredPassageTextsTx(ctx, tx, owner, selected)
	if errors.Is(err, ErrStructuredEvidenceChanged) {
		return nil, errors.Join(err, ErrPersonPassageEvidence)
	}
	if err != nil {
		return nil, err
	}
	if len(excerpts) != len(matched) {
		return nil, errors.Join(ErrStructuredEvidenceChanged, ErrPersonPassageEvidence)
	}
	for i, excerpt := range excerpts {
		if excerpt.PagesLimited {
			return nil, ErrPersonSearchLimit
		}
		if excerpt.DocumentID != matched[i].DocumentID || excerpt.SegmentID != selected[i].SegmentID || len(excerpt.Pages) == 0 || excerpt.Snippet == "" {
			return nil, errors.Join(ErrStructuredEvidenceChanged, ErrPersonPassageEvidence)
		}
		support := label
		matched[i].ExactLabel = &support
		matched[i].Snippet = excerpt.Snippet
		matched[i].Pages = excerpt.Pages
		matched[i].SourceURL = "/documents/" + matched[i].DocumentID.String() + "#page=" + strconv.Itoa(excerpt.Pages[0])
	}
	return matched, nil
}
