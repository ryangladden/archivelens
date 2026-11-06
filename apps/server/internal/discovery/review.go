package discovery

// ReviewContractVersion changes when the criterion categories or status
// meanings change. This checklist describes only what the validated worker
// proposed, never what the user actually requested or what documents contain.
const ReviewContractVersion = "discovery-review-v1"

type ReviewCriterion struct {
	Criterion string `json:"criterion"`
	Status    string `json:"status"` // proposal_present or no_proposal
}

// reviewChecklist deliberately includes all categories even if the worker
// omitted them. A no_proposal status is NOT evidence the user did not ask for
// that criterion. A proposal_present status is NOT verified search intent.
func reviewChecklist(q Interpretation) []ReviewCriterion {
	items := []struct {
		name    string
		present bool
	}{
		{"author", q.Author != nil || q.SelfAuthorshipPhrase != nil},
		{"mentioned_people", len(q.Mentioned) > 0},
		{"document_type", len(q.DocumentTypes) > 0},
		{"date_or_time", q.Date != nil || len(q.UnresolvedTimePhrases) > 0},
		{"medium", len(q.UnsupportedMediumPhrases) > 0},
		{"emotion", len(q.Emotions) > 0},
		{"theme", len(q.Themes) > 0},
		{"semantic_context", q.SemanticQuery != ""},
	}
	result := make([]ReviewCriterion, 0, len(items))
	for _, item := range items {
		status := "no_proposal"
		if item.present {
			status = "proposal_present"
		}
		result = append(result, ReviewCriterion{Criterion: item.name, Status: status})
	}
	return result
}
