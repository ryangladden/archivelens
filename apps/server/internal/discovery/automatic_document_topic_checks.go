package discovery

import "github.com/google/uuid"

// AutomaticDocumentTopicCheck is an INTERNAL best-segment observation for a
// requested taxonomy criterion. CriterionIndex refers to EffectiveCriteria;
// a complete-run document match without best-segment support is NOT a
// verified passage match. This is not exhaustive recall or an HTTP grant.
type AutomaticDocumentTopicCheck struct {
	DocumentID     uuid.UUID
	CriterionIndex int
	Status         string // verified, near, unknown, not_matched, unavailable, not_checked
	ReasonCode     string
}

func setAutomaticDocumentTopicChecks(out *AutomaticTopicWindow, w StructuredWindow) error {
	checks := make([]AutomaticDocumentTopicCheck, 0, len(out.Items)*(len(out.Emotions)+len(out.Themes)))
	byDoc := map[uuid.UUID]map[ScoreCriterion]map[string]ClassificationCriterionStatus{}
	for _, fact := range w.Criteria {
		if byDoc[fact.DocumentID] == nil {
			byDoc[fact.DocumentID] = map[ScoreCriterion]map[string]ClassificationCriterionStatus{}
		}
		if byDoc[fact.DocumentID][fact.Criterion] == nil {
			byDoc[fact.DocumentID][fact.Criterion] = map[string]ClassificationCriterionStatus{}
		}
		if _, exists := byDoc[fact.DocumentID][fact.Criterion][fact.Label]; exists {
			return ErrStructuredEvidenceChanged
		}
		byDoc[fact.DocumentID][fact.Criterion][fact.Label] = fact
	}
	passages := map[uuid.UUID][]ClassifiedSegment{}
	for _, doc := range w.Passages {
		passages[doc.DocumentID] = doc.Segments
	}
	inWindow := map[uuid.UUID]bool{}
	for _, doc := range w.Evidence {
		inWindow[doc.DocumentID] = true
	}
	for _, item := range out.Items {
		id := item.Candidate.DocumentID
		for index, criterion := range out.EffectiveCriteria {
			kind := ScoreEmotion
			switch criterion.Kind {
			case "emotion":
			case "theme":
				kind = ScoreTheme
			default:
				continue
			}
			check := AutomaticDocumentTopicCheck{DocumentID: id, CriterionIndex: index, Status: "not_checked", ReasonCode: "outside_bounded_classification_window"}
			switch {
			case w.ClassificationUnavailable:
				check.Status, check.ReasonCode = "unavailable", "classification_source_unavailable"
			case !inWindow[id]:
			default:
				fact, found := byDoc[id][kind][criterion.Label]
				if !found {
					return ErrStructuredEvidenceChanged
				}
				switch fact.Status {
				case "not_matched":
					check.Status, check.ReasonCode = "not_matched", "complete_current_run_nonmatch"
				case "unknown":
					check.Status, check.ReasonCode = "unknown", "incomplete_current_classification"
				case "matched":
					check.Status, check.ReasonCode = "unknown", "no_best_segment_label_evidence"
					for _, segment := range passages[id] {
						if segment.SegmentID != item.Candidate.BestSegmentID || segment.SegmentID == uuid.Nil {
							continue
						}
						labels := segment.Emotions
						if kind == ScoreTheme {
							labels = segment.Themes
						}
						for _, label := range labels {
							if label == criterion.Label {
								if criterion.Match == "adjacent" {
									check.Status, check.ReasonCode = "near", "best_segment_adjacent_label"
								} else if criterion.Match == "exact" {
									check.Status, check.ReasonCode = "verified", "best_segment_exact_label"
								} else {
									return ErrStructuredEvidenceChanged
								}
							}
						}
					}
				default:
					return ErrStructuredEvidenceChanged
				}
			}
			checks = append(checks, check)
		}
	}
	out.DocumentTopicChecks = checks
	return nil
}
