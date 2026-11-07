package discovery

// StructuredTaxonomyMapping preserves a user-reviewed phrase and the deployed
// label they chose. "adjacent" is an approximation, never exact document
// evidence for the original phrase. This is internal intent, not a score.
type StructuredTaxonomyMapping struct {
	Criterion     ScoreCriterion // emotion or theme
	RequestedTerm string
	Label         string
	Match         string // exact or adjacent
}

func (q ClassificationCandidateQuery) validate() error {
	if err := validateClassificationLabels(q.Emotions, q.Themes); err != nil {
		return err
	}
	if _, _, _, err := structuredHardDateBounds(q.Date); err != nil {
		return err
	}
	if len(q.Mappings) == 0 {
		return nil
	} // existing typed internal callers select exact deployed labels
	allowed := map[classificationCriterionKey]bool{}
	for _, label := range q.Emotions {
		allowed[classificationCriterionKey{Criterion: ScoreEmotion, Label: label}] = true
	}
	for _, label := range q.Themes {
		allowed[classificationCriterionKey{Criterion: ScoreTheme, Label: label}] = true
	}
	seen := map[string]bool{}
	represented := map[classificationCriterionKey]bool{}
	if len(q.Mappings) > 28 {
		return ErrInvalidCandidate
	}
	for _, mapping := range q.Mappings {
		key := classificationCriterionKey{Criterion: mapping.Criterion, Label: mapping.Label}
		identity := string(mapping.Criterion) + "\x00" + mapping.Label + "\x00" + mapping.RequestedTerm
		if !allowed[key] || !validText(mapping.RequestedTerm, 80) || mapping.RequestedTerm == "" ||
			(mapping.Match != "exact" && mapping.Match != "adjacent") || seen[identity] {
			return ErrInvalidCandidate
		}
		seen[identity] = true
		represented[key] = true
	}
	if len(represented) != len(allowed) {
		return ErrInvalidCandidate
	}
	return nil
}
