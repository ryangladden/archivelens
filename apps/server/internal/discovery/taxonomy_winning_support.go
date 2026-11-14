package discovery

import "github.com/google/uuid"

// winningTaxonomySupport is derived from the current selected row in the same
// rank snapshot. The mapping alone or a label on another segment is not proof.
func winningTaxonomySupport(state classifiedRankState, selected uuid.UUID, mapping []taxonomyCursorCriterion) ([]taxonomyCursorCriterion, error) {
	for _, row := range state.Rows {
		if row.SegmentID != selected {
			continue
		}
		emotions := append(append([]string(nil), row.BaseEmotions...), row.SecondaryEmotion)
		contains := func(labels []string, label string) bool {
			for _, l := range labels {
				if l == label {
					return true
				}
			}
			return false
		}
		out := make([]taxonomyCursorCriterion, 0, len(mapping))
		for _, criterion := range mapping {
			if criterion.Kind == ScoreEmotion && contains(emotions, criterion.Label) ||
				criterion.Kind == ScoreTheme && contains(row.Themes, criterion.Label) {
				out = append(out, criterion)
			}
		}
		if len(out) != 0 {
			return out, nil
		}
		return nil, ErrStructuredEvidenceChanged
	}
	return nil, ErrStructuredEvidenceChanged
}
