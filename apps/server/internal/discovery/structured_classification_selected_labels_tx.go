package discovery

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// RecheckTrustedSelectedTaxonomyTx compares the originally checked,
// IN-PROCESS selected segment's requested taxonomy intersection with a
// current permission- and content-checked row in the caller's transaction.
// It does not reconstruct the original plan from a cursor, check other
// segments, prove complete-run rank or grant a response.
func RecheckTrustedSelectedTaxonomyTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, original ClassifiedSegment, requestedEmotions, requestedThemes []string) error {
	if tx == nil || user == uuid.Nil || original.DocumentID == uuid.Nil || original.SegmentID == uuid.Nil ||
		validateClassificationLabels(requestedEmotions, requestedThemes) != nil {
		return ErrInvalidCandidate
	}
	if _, err := LoadStructuredPassageTextsTx(ctx, tx, user, []ClassifiedSegment{original}); err != nil {
		return err
	}
	var basesJSON, themesJSON []byte
	var secondary string
	err := tx.QueryRow(ctx, `SELECT sc.base_emotions,sc.secondary_emotion,sc.themes
  FROM segment_classifications sc WHERE sc.classification_run_id=$1 AND sc.segment_id=$2`, original.ClassificationRunID, original.SegmentID).
		Scan(&basesJSON, &secondary, &themesJSON)
	if err == pgx.ErrNoRows {
		return ErrStructuredEvidenceChanged
	}
	if err != nil {
		return diagnostics.At(err)
	}
	var bases, themes []string
	if json.Unmarshal(basesJSON, &bases) != nil || json.Unmarshal(themesJSON, &themes) != nil {
		return ErrStructuredEvidenceChanged
	}
	requestedBase := make(map[string]bool, len(requestedEmotions))
	requestedTheme := make(map[string]bool, len(requestedThemes))
	for _, label := range requestedEmotions {
		requestedBase[label] = true
	}
	for _, label := range requestedThemes {
		requestedTheme[label] = true
	}
	currentBase := map[string]bool{}
	currentTheme := map[string]bool{}
	for _, label := range bases {
		if requestedBase[label] {
			currentBase[label] = true
		}
	}
	if requestedBase[secondary] {
		currentBase[secondary] = true
	}
	for _, label := range themes {
		if requestedTheme[label] {
			currentTheme[label] = true
		}
	}
	if !sameSelectedLabels(currentBase, original.Emotions, requestedBase) || !sameSelectedLabels(currentTheme, original.Themes, requestedTheme) {
		return ErrStructuredEvidenceChanged
	}
	return nil
}

func sameSelectedLabels(current map[string]bool, earlier []string, requested map[string]bool) bool {
	if len(current) != len(earlier) {
		return false
	}
	seen := map[string]bool{}
	for _, label := range earlier {
		if !requested[label] || seen[label] || !current[label] {
			return false
		}
		seen[label] = true
	}
	return true
}
