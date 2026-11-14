package discovery

import "sort"

// taxonomyCursorCriterion is an in-process, public-vocabulary-only input for
// a possible future, separately reviewed criterion-mapping witness. It MUST
// NOT be written to a window or ticket by this helper. Original query and
// RequestedTerm are intentionally absent; a keyed query fingerprint separately
// binds the original private plan but cannot reconstruct this mapping.
type taxonomyCursorCriterion struct {
	Kind  ScoreCriterion
	Label string
	Match string
}

// canonicalTaxonomyCursorMapping retains only the deployed label/category and
// exact/adjacent tier needed to rerun taxonomy-only candidate selection and
// winner order. The original full plan must have been independently validated
// at creation; this helper cannot interpret user input or authorize a page.
func canonicalTaxonomyCursorMapping(plan AutomaticCriteriaPlan) ([]taxonomyCursorCriterion, error) {
	if len(plan.People) > 0 || len(plan.DocumentTypes) > 0 || plan.Date != nil || plan.SemanticQuery != "" ||
		len(plan.Unserved) > 0 || plan.ScopeLimited || plan.SelfAuthorProposal != nil ||
		len(plan.Emotions)+len(plan.Themes) == 0 || len(plan.Emotions)+len(plan.Themes) > 28 {
		return nil, ErrAutomaticCriteriaUnserved
	}
	mapping := make([]taxonomyCursorCriterion, 0, len(plan.Emotions)+len(plan.Themes))
	emotions, themes := map[string]bool{}, map[string]bool{}
	seen := map[taxonomyCursorCriterion]bool{}
	for _, group := range []struct {
		criteria []AutomaticTaxonomyCriterion
		kind     ScoreCriterion
		labels   map[string]bool
	}{{plan.Emotions, ScoreEmotion, emotions}, {plan.Themes, ScoreTheme, themes}} {
		for _, criterion := range group.criteria {
			if criterion.Label == "" || criterion.Match != "exact" && criterion.Match != "adjacent" {
				return nil, ErrInvalidCandidate
			}
			group.labels[criterion.Label] = true
			item := taxonomyCursorCriterion{Kind: group.kind, Label: criterion.Label, Match: criterion.Match}
			if !seen[item] {
				mapping = append(mapping, item)
				seen[item] = true
			}
		}
	}
	unique := func(labels map[string]bool) []string {
		out := make([]string, 0, len(labels))
		for label := range labels {
			out = append(out, label)
		}
		sort.Strings(out)
		return out
	}
	if err := validateClassificationLabels(unique(emotions), unique(themes)); err != nil {
		return nil, err
	}
	sort.Slice(mapping, func(i, j int) bool {
		if mapping[i].Kind != mapping[j].Kind {
			return mapping[i].Kind < mapping[j].Kind
		}
		if mapping[i].Label != mapping[j].Label {
			return mapping[i].Label < mapping[j].Label
		}
		return mapping[i].Match < mapping[j].Match
	})
	return mapping, nil
}
