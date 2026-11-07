package discovery

import (
	"github.com/google/uuid"
	"reflect"
	"slices"
)

// StructuredMetadataCriterion is a document-level assessment from CURRENT
// permission-scoped evidence, never a model interpretation or a search grant.
// Missing Person/edge evidence is unknown: hidden associations and capped
// lists cannot prove that a requested identity or relationship is absent.
type StructuredMetadataCriterion struct {
	DocumentID uuid.UUID
	Criterion  ScoreCriterion // author, mention, type, date
	Status     string         // verified, near, unknown, not_matched
}

func EvaluateStructuredMetadata(e StructuredEvidence, q *StructuredCandidateQuery, date *DateIntent) ([]StructuredMetadataCriterion, error) {
	if e.DocumentID == uuid.Nil {
		return nil, ErrInvalidCandidate
	}
	if q != nil {
		if err := q.validate(); err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(q.Date, date) {
			return nil, ErrInvalidCandidate
		}
	}
	if _, _, _, err := structuredHardDateBounds(date); err != nil {
		return nil, err
	}
	result := []StructuredMetadataCriterion{}
	if q != nil {
		if q.AuthorID != uuid.Nil || q.AuthorRelationship != "" {
			status := "unknown"
			for _, person := range e.People {
				if person.Role != "author" || q.AuthorID != uuid.Nil && person.PersonID != q.AuthorID {
					continue
				}
				if q.AuthorRelationship != "" && !hasStructuredEdge(e, "to_user", uuid.Nil, person.PersonID, q.AuthorRelationship) {
					continue
				}
				status = "verified"
				break
			}
			result = append(result, StructuredMetadataCriterion{e.DocumentID, ScoreAuthor, status})
		}
		if q.MentionID != uuid.Nil || q.MentionRelationshipToUser != "" || q.MentionRelationshipToAuthor != "" {
			status := "unknown"
			for _, person := range e.People {
				if person.Role != "mention" || q.MentionID != uuid.Nil && person.PersonID != q.MentionID {
					continue
				}
				if q.MentionRelationshipToUser != "" && !hasStructuredEdge(e, "to_user", uuid.Nil, person.PersonID, q.MentionRelationshipToUser) {
					continue
				}
				if q.MentionRelationshipToAuthor != "" && !mentionedByAuthor(e, person.PersonID, q) {
					continue
				}
				status = "verified"
				break
			}
			result = append(result, StructuredMetadataCriterion{e.DocumentID, ScoreMention, status})
		}
		if len(q.selectedDocumentTypes()) > 0 {
			status := "unknown"
			if slices.Contains(q.selectedDocumentTypes(), e.DocumentType) {
				status = "verified"
			} else if e.DocumentType == "letter" || e.DocumentType == "journal" {
				status = "not_matched"
			}
			result = append(result, StructuredMetadataCriterion{e.DocumentID, ScoreType, status})
		}
	}
	if date != nil {
		match, err := EvaluateStoredDateWithPrecision(date, e.DocumentDate, e.DatePrecision)
		if err != nil {
			return nil, err
		}
		if date.Hard && !match.Eligible {
			return nil, ErrStructuredEvidenceChanged
		}
		result = append(result, StructuredMetadataCriterion{e.DocumentID, ScoreDate, match.Status})
	}
	return result, nil
}

func mentionedByAuthor(e StructuredEvidence, mention uuid.UUID, q *StructuredCandidateQuery) bool {
	for _, person := range e.People {
		if person.Role != "author" || q.AuthorID != uuid.Nil && person.PersonID != q.AuthorID {
			continue
		}
		if hasStructuredEdge(e, "to_author", person.PersonID, mention, q.MentionRelationshipToAuthor) {
			return true
		}
	}
	return false
}

func hasStructuredEdge(e StructuredEvidence, scope string, from, to uuid.UUID, requested string) bool {
	options := candidateRelationshipOptions(requested)
	for _, edge := range e.Edges {
		if edge.Scope != scope || edge.ToPersonID != to || from != uuid.Nil && edge.FromPersonID != from {
			continue
		}
		for _, term := range options {
			if edge.Relationship == term {
				return true
			}
		}
	}
	return false
}
