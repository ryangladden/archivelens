package discovery

import (
	"reflect"
	"sort"

	"github.com/google/uuid"
)

// StructuredRolePriority is an INTERNAL ordering diagnostic over the current
// bounded window, not a relevance percentage, ranking release, or public
// result. Only shown, current verified segment references supply topical
// support; unserved semantic wording is NEVER treated as relevant evidence.
type StructuredRolePriority struct {
	DocumentID                 uuid.UUID
	TopicTier                  string // substantive, related, unsupported, not_applicable
	AuthorMatches              int
	MentionMatches             int
	BestPassageExactCategories int // emotion/theme supported together by ONE shown segment (0..2)
}

func PrioritizeStructuredRoleEvidence(q StructuredWindowRequest, w StructuredWindow, explanations StructuredWindowExplanations) ([]StructuredRolePriority, error) {
	checked, err := ExplainStructuredWindow(q, w)
	if err != nil || !reflect.DeepEqual(checked, explanations) {
		return nil, ErrStructuredEvidenceChanged
	}
	if len(explanations.Documents) != len(w.Evidence) || len(w.Evidence) > MaxStructuredDocuments {
		return nil, ErrStructuredEvidenceChanged
	}
	exact := map[classificationCriterionKey]bool{}
	adjacent := map[classificationCriterionKey]bool{}
	if q.Taxonomy != nil {
		if err := q.Taxonomy.validate(); err != nil {
			return nil, err
		}
		if len(q.Taxonomy.Mappings) == 0 {
			for _, label := range q.Taxonomy.Emotions {
				exact[classificationCriterionKey{Criterion: ScoreEmotion, Label: label}] = true
			}
			for _, label := range q.Taxonomy.Themes {
				exact[classificationCriterionKey{Criterion: ScoreTheme, Label: label}] = true
			}
		} else {
			for _, mapping := range q.Taxonomy.Mappings {
				key := classificationCriterionKey{Criterion: mapping.Criterion, Label: mapping.Label}
				if mapping.Match == "exact" {
					exact[key] = true
				} else {
					adjacent[key] = true
				}
			}
		}
	}
	passages := map[uuid.UUID]ClassifiedDocumentEvidence{}
	for _, item := range w.Passages {
		if _, exists := passages[item.DocumentID]; exists {
			return nil, ErrStructuredEvidenceChanged
		}
		passages[item.DocumentID] = item
	}
	evidence := map[uuid.UUID]bool{}
	for _, item := range w.Evidence {
		if item.DocumentID == uuid.Nil || evidence[item.DocumentID] {
			return nil, ErrStructuredEvidenceChanged
		}
		evidence[item.DocumentID] = true
	}
	result := make([]StructuredRolePriority, 0, len(w.Evidence))
	for _, doc := range explanations.Documents {
		if !evidence[doc.DocumentID] {
			return nil, ErrStructuredEvidenceChanged
		}
		delete(evidence, doc.DocumentID)
		item := StructuredRolePriority{DocumentID: doc.DocumentID, TopicTier: "not_applicable"}
		related := false
		authors, mentions := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
		generalAuthor, generalMention := false, false
		for _, criterion := range doc.Criteria {
			if criterion.Status != "verified" {
				continue
			}
			switch criterion.Criterion {
			case ScoreAuthor:
				id := uuid.Nil
				if criterion.SelectionIndex == 0 {
					if q.Metadata != nil {
						id = q.Metadata.AuthorID
					}
				} else if criterion.SelectionIndex <= len(q.AuthorAlternatives) {
					id = q.AuthorAlternatives[criterion.SelectionIndex-1].AuthorID
				}
				if id == uuid.Nil {
					generalAuthor = true
				} else {
					authors[id] = true
				}
			case ScoreMention:
				id := uuid.Nil
				if criterion.SelectionIndex == 0 {
					if q.Metadata != nil {
						id = q.Metadata.MentionID
					}
				} else if criterion.SelectionIndex <= len(q.MentionAlternatives) {
					id = q.MentionAlternatives[criterion.SelectionIndex-1].MentionID
				}
				if id == uuid.Nil {
					generalMention = true
				} else {
					mentions[id] = true
				}
			}
		}
		item.AuthorMatches, item.MentionMatches = len(authors), len(mentions)
		// A relationship-only criterion may refer to an already counted Person.
		// It can satisfy a role but cannot prove an additional distinct Person.
		if generalAuthor && item.AuthorMatches == 0 {
			item.AuthorMatches = 1
		}
		if generalMention && item.MentionMatches == 0 {
			item.MentionMatches = 1
		}
		if q.Taxonomy != nil {
			item.TopicTier = "unsupported"
			if related {
				item.TopicTier = "related"
			}
			for _, segment := range passages[doc.DocumentID].Segments {
				emotion, theme := false, false
				for _, label := range segment.Emotions {
					key := classificationCriterionKey{Criterion: ScoreEmotion, Label: label}
					if exact[key] {
						emotion = true
					}
					if adjacent[key] {
						related = true
					}
				}
				for _, label := range segment.Themes {
					key := classificationCriterionKey{Criterion: ScoreTheme, Label: label}
					if exact[key] {
						theme = true
					}
					if adjacent[key] {
						related = true
					}
				}
				categories := 0
				if emotion {
					categories++
				}
				if theme {
					categories++
				}
				if categories > item.BestPassageExactCategories {
					item.BestPassageExactCategories = categories
				}
			}
			if item.BestPassageExactCategories > 0 {
				item.TopicTier = "substantive"
			}
		} else if q.UnservedSemantic != "" {
			item.TopicTier = "unsupported"
		}
		result = append(result, item)
	}
	if len(evidence) != 0 {
		return nil, ErrStructuredEvidenceChanged
	}
	tier := func(s string) int {
		switch s {
		case "substantive":
			return 3
		case "related":
			return 2
		case "not_applicable":
			return 1
		}
		return 0
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if tier(a.TopicTier) != tier(b.TopicTier) {
			return tier(a.TopicTier) > tier(b.TopicTier)
		}
		if a.BestPassageExactCategories != b.BestPassageExactCategories {
			return a.BestPassageExactCategories > b.BestPassageExactCategories
		}
		both := func(v StructuredRolePriority) bool { return v.AuthorMatches > 0 && v.MentionMatches > 0 }
		if both(a) != both(b) {
			return both(a)
		}
		any := func(v StructuredRolePriority) bool { return v.AuthorMatches > 0 || v.MentionMatches > 0 }
		if any(a) != any(b) {
			return any(a)
		}
		// Extra permitted associations break ties only. No additive points.
		if a.AuthorMatches+a.MentionMatches != b.AuthorMatches+b.MentionMatches {
			return a.AuthorMatches+a.MentionMatches > b.AuthorMatches+b.MentionMatches
		}
		return a.DocumentID.String() < b.DocumentID.String()
	})
	return result, nil
}
