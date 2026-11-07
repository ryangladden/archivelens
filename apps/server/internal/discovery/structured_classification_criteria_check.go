package discovery

import "github.com/google/uuid"

type classificationCriterionKey struct {
	DocumentID uuid.UUID
	Criterion  ScoreCriterion
	Label      string
}

// checkClassificationCriteria detects authorization/revision disagreement
// between two independent reads rather than returning contradictory evidence.
// The per-label list must be complete, unique, and consistent with the
// document-level current-run status. Neither a missing row nor a capped
// passage list is proof of a verified nonmatch.
func checkClassificationCriteria(ids []uuid.UUID, q ClassificationCandidateQuery, overall map[uuid.UUID]string, rows []ClassificationCriterionStatus) ([]ClassificationCriterionStatus, error) {
	permitted := make(map[classificationCriterionKey]bool, len(ids)*(len(q.Emotions)+len(q.Themes)))
	for _, id := range ids {
		for _, label := range q.Emotions {
			permitted[classificationCriterionKey{id, ScoreEmotion, label}] = true
		}
		for _, label := range q.Themes {
			permitted[classificationCriterionKey{id, ScoreTheme, label}] = true
		}
	}
	if len(rows) != len(permitted) {
		return nil, ErrStructuredEvidenceChanged
	}
	found := make(map[classificationCriterionKey]ClassificationCriterionStatus, len(rows))
	matched := make(map[uuid.UUID]bool, len(ids))
	for _, row := range rows {
		key := classificationCriterionKey{row.DocumentID, row.Criterion, row.Label}
		if !permitted[key] {
			return nil, ErrStructuredEvidenceChanged
		}
		if _, duplicate := found[key]; duplicate {
			return nil, ErrStructuredEvidenceChanged
		}
		switch overall[row.DocumentID] {
		case "matched", "not_matched":
			if row.Status != "matched" && row.Status != "not_matched" {
				return nil, ErrStructuredEvidenceChanged
			}
		case "unknown":
			if row.Status != "unknown" {
				return nil, ErrStructuredEvidenceChanged
			}
		default:
			return nil, ErrStructuredEvidenceChanged
		}
		if row.Status == "matched" {
			matched[row.DocumentID] = true
		}
		found[key] = row
	}
	output := make([]ClassificationCriterionStatus, 0, len(rows))
	for _, id := range ids {
		if (overall[id] == "matched") != matched[id] {
			return nil, ErrStructuredEvidenceChanged
		}
		for _, label := range q.Emotions {
			key := classificationCriterionKey{id, ScoreEmotion, label}
			item, ok := found[key]
			if !ok {
				return nil, ErrStructuredEvidenceChanged
			}
			output = append(output, item)
		}
		for _, label := range q.Themes {
			key := classificationCriterionKey{id, ScoreTheme, label}
			item, ok := found[key]
			if !ok {
				return nil, ErrStructuredEvidenceChanged
			}
			output = append(output, item)
		}
	}
	return output, nil
}
