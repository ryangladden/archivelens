package discovery

import "github.com/google/uuid"

// checkCompleteTaxonomyWinner checks an already trusted, complete in-process
// run against the same limited taxonomy-only tier/category/ID ordering used by
// SelectFusedBestPassages. It conservatively refuses a selected passage if a
// competing segment in the full run is stronger, even when the earlier
// three-passage preview did not include that competitor. It cannot prove that
// state was captured at ORIGINAL ranking time or authorize a cursor page.
func checkCompleteTaxonomyWinner(state classifiedRankState, selected uuid.UUID, emotions, themes []AutomaticTaxonomyCriterion) error {
	if selected == uuid.Nil || len(emotions)+len(themes) == 0 || len(state.Rows) == 0 ||
		len(state.Rows) != state.ClassificationCount || state.ClassificationCount != state.SegmentationCount ||
		state.ClassificationCount > maxClassifiedWindowRunSegments {
		return ErrStructuredEvidenceChanged
	}
	type mapping struct{ exact, adjacent bool }
	requested := map[classificationCriterionKey]mapping{}
	uniqueEmotions, uniqueThemes := []string{}, []string{}
	for _, group := range []struct {
		criteria []AutomaticTaxonomyCriterion
		kind     ScoreCriterion
		labels   *[]string
	}{{emotions, ScoreEmotion, &uniqueEmotions}, {themes, ScoreTheme, &uniqueThemes}} {
		seen := map[string]bool{}
		for _, criterion := range group.criteria {
			if criterion.Match != "exact" && criterion.Match != "adjacent" || criterion.Label == "" {
				return ErrInvalidCandidate
			}
			key := classificationCriterionKey{Criterion: group.kind, Label: criterion.Label}
			value := requested[key]
			if criterion.Match == "exact" {
				value.exact = true
			} else {
				value.adjacent = true
			}
			requested[key] = value
			if !seen[criterion.Label] {
				*group.labels = append(*group.labels, criterion.Label)
				seen[criterion.Label] = true
			}
		}
	}
	if err := validateClassificationLabels(uniqueEmotions, uniqueThemes); err != nil {
		return err
	}
	type strength struct {
		exact, adjacent int
		id              uuid.UUID
	}
	better := func(a, b strength) bool {
		// A segment with exact support outranks adjacent-only support; within
		// either tier categories are counted once each, never once per label.
		if (a.exact > 0) != (b.exact > 0) {
			return a.exact > 0
		}
		if a.exact != b.exact {
			return a.exact > b.exact
		}
		if a.adjacent != b.adjacent {
			return a.adjacent > b.adjacent
		}
		return a.id.String() < b.id.String()
	}
	var winner strength
	foundSelected := false
	seenSegments := make(map[uuid.UUID]bool, len(state.Rows))
	for _, row := range state.Rows {
		if row.SegmentID == uuid.Nil || seenSegments[row.SegmentID] {
			return ErrStructuredEvidenceChanged
		}
		seenSegments[row.SegmentID] = true
		if row.SegmentID == selected {
			foundSelected = true
		}
		categoriesExact, categoriesAdjacent := map[ScoreCriterion]bool{}, map[ScoreCriterion]bool{}
		for _, label := range append(append([]string(nil), row.BaseEmotions...), row.SecondaryEmotion) {
			if label != "" {
				match := requested[classificationCriterionKey{Criterion: ScoreEmotion, Label: label}]
				categoriesExact[ScoreEmotion] = categoriesExact[ScoreEmotion] || match.exact
				categoriesAdjacent[ScoreEmotion] = categoriesAdjacent[ScoreEmotion] || match.adjacent
			}
		}
		for _, label := range row.Themes {
			match := requested[classificationCriterionKey{Criterion: ScoreTheme, Label: label}]
			categoriesExact[ScoreTheme] = categoriesExact[ScoreTheme] || match.exact
			categoriesAdjacent[ScoreTheme] = categoriesAdjacent[ScoreTheme] || match.adjacent
		}
		candidate := strength{id: row.SegmentID}
		for _, kind := range []ScoreCriterion{ScoreEmotion, ScoreTheme} {
			if categoriesExact[kind] {
				candidate.exact++
			} else if categoriesAdjacent[kind] {
				candidate.adjacent++
			}
		}
		if winner.id == uuid.Nil || better(candidate, winner) {
			winner = candidate
		}
	}
	if !foundSelected || winner.id != selected || winner.exact == 0 && winner.adjacent == 0 {
		return ErrStructuredEvidenceChanged
	}
	return nil
}
