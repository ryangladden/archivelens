package discovery

import "github.com/google/uuid"

// AutomaticDocumentCriterion is an INTERNAL observation about one checked
// bounded candidate, indexed into the API-owned EffectiveCriteria snapshot.
// Neither a verified item nor an unverified ANN hit proves complete recall,
// response-time authorization, or that the whole query matched this document.
type AutomaticDocumentCriterion struct {
	CriterionIndex int
	Status         string // verified, near, unknown, not_matched, unavailable, not_checked, unverified
	ReasonCode     string
}

type AutomaticDocumentCriteria struct {
	DocumentID          uuid.UUID
	CandidateLimited    bool                         // a bounded source/candidate cap cannot prove an archive nonmatch
	SemanticApproximate bool                         // ANN remains approximate even if it did not fill its window
	Checks              []AutomaticDocumentCriterion // one per attempted criterion, in snapshot order
}

func setAutomaticDocumentCriteria(out *AutomaticTopicWindow) error {
	if len(out.DateChecks) > 0 && len(out.DateChecks) != len(out.Items) {
		return ErrStructuredEvidenceChanged
	}
	expectedTopics := 0
	for _, c := range out.EffectiveCriteria {
		if c.Kind == "emotion" || c.Kind == "theme" {
			expectedTopics++
		}
	}
	if len(out.DocumentTopicChecks) != len(out.Items)*expectedTopics {
		return ErrStructuredEvidenceChanged
	}
	result := make([]AutomaticDocumentCriteria, 0, len(out.Items))
	topicOffset := 0
	for itemIndex, item := range out.Items {
		candidate := item.Candidate
		if candidate.DocumentID == uuid.Nil {
			return ErrStructuredEvidenceChanged
		}
		document := AutomaticDocumentCriteria{DocumentID: candidate.DocumentID, CandidateLimited: candidate.CandidateLimited,
			SemanticApproximate: out.SemanticApproximate, Checks: make([]AutomaticDocumentCriterion, 0, len(out.EffectiveCriteria))}
		for index, criterion := range out.EffectiveCriteria {
			check := AutomaticDocumentCriterion{CriterionIndex: index}
			switch criterion.Kind {
			case "document_type":
				check.Status = candidate.TypeStatus
				check.ReasonCode = "checked_document_type"
				if check.Status == "not_checked" || check.Status == "unavailable" {
					check.ReasonCode = "metadata_source_not_checked"
				}
				if !validAutomaticDocumentStatus(check.Status, "verified", "unknown", "not_matched", "unavailable", "not_checked") {
					return ErrStructuredEvidenceChanged
				}
			case "date":
				if len(out.DateChecks) != len(out.Items) || out.DateChecks[itemIndex].DocumentID != candidate.DocumentID || out.DateChecks[itemIndex].Status != candidate.DateStatus {
					return ErrStructuredEvidenceChanged
				}
				check.Status = out.DateChecks[itemIndex].Status
				check.ReasonCode = "current_stored_date_precision"
				if !validAutomaticDocumentStatus(check.Status, "verified", "near", "unknown") || criterion.Date == nil || criterion.Date.Hard && check.Status != "verified" {
					return ErrStructuredEvidenceChanged
				}
			case "emotion", "theme":
				fact := out.DocumentTopicChecks[topicOffset]
				topicOffset++
				if fact.DocumentID != candidate.DocumentID || fact.CriterionIndex != index || !validAutomaticDocumentStatus(fact.Status, "verified", "near", "unknown", "not_matched", "unavailable", "not_checked") {
					return ErrStructuredEvidenceChanged
				}
				check.Status, check.ReasonCode = fact.Status, fact.ReasonCode
			case "author":
				check.Status = candidate.AuthorStatus
				check.ReasonCode = "checked_author_role"
				if !validAutomaticDocumentStatus(check.Status, "verified", "unknown", "unavailable", "not_checked") {
					return ErrStructuredEvidenceChanged
				}
			case "mentioned":
				if len(out.MentionPositions) != len(candidate.MentionCriteria) {
					return ErrStructuredEvidenceChanged
				}
				seen := false
				check.Status = "not_checked"
				check.ReasonCode = "outside_bounded_mention_window"
				for selection, fact := range candidate.MentionCriteria {
					if fact.SelectionIndex != selection || fact.Criterion != ScoreMention || !validAutomaticDocumentStatus(fact.Status, "verified", "unknown", "unavailable", "not_checked") {
						return ErrStructuredEvidenceChanged
					}
					if out.MentionPositions[selection] != criterion.Position {
						continue
					}
					seen = true
					switch fact.Status {
					case "verified":
						check.Status, check.ReasonCode = "verified", "checked_positional_mention"
					case "unknown":
						if check.Status != "verified" {
							check.Status, check.ReasonCode = "unknown", "unproven_positional_mention"
						}
					case "unavailable":
						if check.Status == "not_checked" {
							check.Status, check.ReasonCode = "unavailable", "metadata_source_unavailable"
						}
					}
				}
				if !seen {
					return ErrStructuredEvidenceChanged
				}
			case "semantic_context":
				switch out.SemanticStatus {
				case "failed":
					check.Status, check.ReasonCode = "unavailable", "semantic_source_unavailable"
				case "ok":
					if candidate.ANNSelected {
						check.Status, check.ReasonCode = "unverified", "uncalibrated_ann_candidate"
					} else {
						check.Status, check.ReasonCode = "not_checked", "outside_bounded_ann_window"
					}
				default:
					return ErrStructuredEvidenceChanged
				}
			default:
				return ErrStructuredEvidenceChanged
			}
			document.Checks = append(document.Checks, check)
		}
		result = append(result, document)
	}
	out.DocumentCriteria = result
	return nil
}

func validAutomaticDocumentStatus(status string, allowed ...string) bool {
	for _, value := range allowed {
		if status == value {
			return true
		}
	}
	return false
}
