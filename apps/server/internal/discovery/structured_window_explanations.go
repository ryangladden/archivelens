package discovery

import (
	"reflect"

	"github.com/google/uuid"
)

// StructuredWindowExplanations is an INTERNAL diagnostic assembled only from
// a freshly loaded, permission-scoped StructuredWindow. It has no score,
// private Person fields, snippets, page citations, or public serialization
// contract. In particular, constructing this shape is not response-time
// authorization; a future HTTP response must recheck access before delivery.
type StructuredWindowExplanations struct {
	Documents                 []StructuredDocumentExplanation
	CandidateLimited          bool
	MetadataUnavailable       bool
	ClassificationUnavailable bool
}

type StructuredDocumentExplanation struct {
	DocumentID uuid.UUID
	Criteria   []StructuredCriterionExplanation
	// Segment references are in the original checked window, not in this
	// explanation. A capped preview cannot change a complete-run nonmatch.
	PassagePreviewLimited bool
}

type StructuredCriterionExplanation struct {
	Criterion      ScoreCriterion
	SelectionIndex int    // zero for first mentioned criterion; remaining positions follow review
	Label          string // deployed label only; empty for document metadata
	RequestedTerm  string // user-reviewed term, never provider-supplied evidence
	Status         string // verified, near, unknown, unavailable, not_matched
	ReasonCode     string // stable, Go-owned; never provider-supplied prose
}

// ExplainStructuredWindow refuses contradictory or partial window data. It
// does not itself read permissions and MUST NOT be used on a saved window or
// directly as a public search response. Source failures remain explicit even
// when the other independent source returned authorized documents.
func ExplainStructuredWindow(q StructuredWindowRequest, w StructuredWindow) (StructuredWindowExplanations, error) {
	out := StructuredWindowExplanations{Documents: []StructuredDocumentExplanation{}, CandidateLimited: w.CandidateLimited,
		MetadataUnavailable: w.MetadataUnavailable, ClassificationUnavailable: w.ClassificationUnavailable}
	if q.Metadata == nil && q.Taxonomy == nil || q.Metadata == nil && w.MetadataUnavailable || q.Taxonomy == nil && w.ClassificationUnavailable ||
		q.Metadata != nil && q.Metadata.validate() != nil || validateMentionAlternatives(q) != nil || validateUnservedStructuredIntent(q) != nil || q.Taxonomy != nil && q.Taxonomy.validate() != nil ||
		q.Metadata != nil && q.Taxonomy != nil && !reflect.DeepEqual(q.Metadata.Date, q.Taxonomy.Date) || len(w.Evidence) > MaxStructuredDocuments {
		return StructuredWindowExplanations{}, ErrInvalidCandidate
	}
	date := (*DateIntent)(nil)
	metadata := q.Metadata
	if q.Metadata != nil {
		date = q.Metadata.Date
	}
	if q.Taxonomy != nil {
		date = q.Taxonomy.Date
	}
	// If metadata candidate discovery failed, the loader does not claim
	// author/type/mention matches from the alternative taxonomy window.
	if w.MetadataUnavailable {
		metadata = nil
	}
	expectedMetadata := []StructuredMetadataCriterion{}
	ids := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, e := range w.Evidence {
		if e.DocumentID == uuid.Nil || seen[e.DocumentID] {
			return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
		}
		seen[e.DocumentID] = true
		ids = append(ids, e.DocumentID)
		assessed, err := EvaluateStructuredMetadata(e, metadata, date)
		if err != nil {
			return StructuredWindowExplanations{}, err
		}
		expectedMetadata = append(expectedMetadata, assessed...)
		if metadata != nil {
			for index, alt := range q.MentionAlternatives {
				other, err := EvaluateStructuredMetadata(e, &alt, date)
				if err != nil {
					return StructuredWindowExplanations{}, err
				}
				for _, item := range other {
					if item.Criterion == ScoreMention {
						item.SelectionIndex = index + 1
						expectedMetadata = append(expectedMetadata, item)
					}
				}
			}
		}
	}
	if !reflect.DeepEqual(expectedMetadata, w.MetadataCriteria) {
		return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
	}
	if q.Taxonomy == nil || w.ClassificationUnavailable {
		if len(w.Criteria) > 0 || len(w.Classification) > 0 || len(w.Passages) > 0 {
			return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
		}
	} else {
		overall := make(map[uuid.UUID]string, len(ids))
		if len(w.Classification) != len(ids) {
			return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
		}
		for _, item := range w.Classification {
			if !seen[item.DocumentID] || overall[item.DocumentID] != "" {
				return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
			}
			overall[item.DocumentID] = item.Status
		}
		checked, err := checkClassificationCriteria(ids, *q.Taxonomy, overall, w.Criteria)
		// The evidence reader orders by document ID; the criterion reader
		// retains the merged candidate order. Completeness, membership and
		// uniqueness are checked above; ordering is not evidence.
		if err != nil || len(checked) != len(w.Criteria) {
			return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
		}
		passages, err := checkClassifiedPassages(w.Criteria, w.Classification, w.Passages)
		if err != nil || !reflect.DeepEqual(passages, w.Passages) {
			return StructuredWindowExplanations{}, ErrStructuredEvidenceChanged
		}
	}
	metadataByDoc := map[uuid.UUID][]StructuredMetadataCriterion{}
	for _, criterion := range w.MetadataCriteria {
		metadataByDoc[criterion.DocumentID] = append(metadataByDoc[criterion.DocumentID], criterion)
	}
	labelsByDoc := map[uuid.UUID][]ClassificationCriterionStatus{}
	for _, criterion := range w.Criteria {
		labelsByDoc[criterion.DocumentID] = append(labelsByDoc[criterion.DocumentID], criterion)
	}
	limitedByDoc := map[uuid.UUID]bool{}
	for _, doc := range w.Passages {
		limitedByDoc[doc.DocumentID] = doc.Limited
	}
	for _, e := range w.Evidence {
		doc := StructuredDocumentExplanation{DocumentID: e.DocumentID, Criteria: []StructuredCriterionExplanation{}, PassagePreviewLimited: limitedByDoc[e.DocumentID]}
		// Keep requested-but-unavailable metadata explicit. There is no
		// negative Person inference from absent/capped associations.
		if w.MetadataUnavailable && q.Metadata != nil {
			for _, criterion := range requestedMetadataCriteria(q.Metadata) {
				doc.Criteria = append(doc.Criteria, StructuredCriterionExplanation{Criterion: criterion, Status: "unavailable", ReasonCode: "metadata_source_unavailable"})
			}
			for index := range q.MentionAlternatives {
				doc.Criteria = append(doc.Criteria, StructuredCriterionExplanation{Criterion: ScoreMention, SelectionIndex: index + 1, Status: "unavailable", ReasonCode: "metadata_source_unavailable"})
			}
		}
		for _, item := range metadataByDoc[e.DocumentID] {
			doc.Criteria = append(doc.Criteria, StructuredCriterionExplanation{Criterion: item.Criterion, SelectionIndex: item.SelectionIndex, Status: item.Status, ReasonCode: metadataReason(item)})
		}
		if q.Taxonomy != nil {
			doc.Criteria = append(doc.Criteria, explainTaxonomyMappings(*q.Taxonomy, labelsByDoc[e.DocumentID], w.ClassificationUnavailable)...)
		}
		if q.UnservedRelative != nil {
			doc.Criteria = append(doc.Criteria, StructuredCriterionExplanation{Criterion: ScoreDate, RequestedTerm: q.UnservedRelative.Phrase, Status: "unavailable", ReasonCode: "relative_date_bounds_not_accepted"})
		}
		if q.UnservedSemantic != "" {
			doc.Criteria = append(doc.Criteria, StructuredCriterionExplanation{Criterion: ScoreContext, Status: "unavailable", ReasonCode: "semantic_lane_not_integrated"})
		}
		out.Documents = append(out.Documents, doc)
	}
	return out, nil
}

// Each reviewed phrase stays distinct, even if several phrases share one
// deployed label. This is not a score: a later score must collapse duplicate
// label evidence and cap adjacent credit separately.
func explainTaxonomyMappings(q ClassificationCandidateQuery, rows []ClassificationCriterionStatus, unavailable bool) []StructuredCriterionExplanation {
	mappings := q.Mappings
	if len(mappings) == 0 {
		for _, label := range q.Emotions {
			mappings = append(mappings, StructuredTaxonomyMapping{Criterion: ScoreEmotion, Label: label, Match: "exact"})
		}
		for _, label := range q.Themes {
			mappings = append(mappings, StructuredTaxonomyMapping{Criterion: ScoreTheme, Label: label, Match: "exact"})
		}
	}
	byLabel := map[classificationCriterionKey]string{}
	for _, row := range rows {
		byLabel[classificationCriterionKey{Criterion: row.Criterion, Label: row.Label}] = row.Status
	}
	out := make([]StructuredCriterionExplanation, 0, len(mappings))
	for _, mapping := range mappings {
		item := StructuredCriterionExplanation{Criterion: mapping.Criterion, Label: mapping.Label, RequestedTerm: mapping.RequestedTerm}
		status := byLabel[classificationCriterionKey{Criterion: mapping.Criterion, Label: mapping.Label}]
		switch {
		case unavailable:
			item.Status, item.ReasonCode = "unavailable", "classification_source_unavailable"
		case status == "matched" && mapping.Match == "adjacent":
			item.Status, item.ReasonCode = "near", "adjacent_label_current_match"
		case status == "matched":
			item.Status, item.ReasonCode = "verified", "complete_current_classification_match"
		case status == "not_matched" && mapping.Match == "adjacent":
			item.Status, item.ReasonCode = "unknown", "adjacent_label_absence_not_proof"
		case status == "not_matched":
			item.Status, item.ReasonCode = "not_matched", "complete_current_classification_nonmatch"
		default:
			item.Status, item.ReasonCode = "unknown", "classification_coverage_unknown"
		}
		out = append(out, item)
	}
	return out
}

func requestedMetadataCriteria(q *StructuredCandidateQuery) []ScoreCriterion {
	result := []ScoreCriterion{}
	if q.AuthorID != uuid.Nil || len(q.authorTerms()) > 0 {
		result = append(result, ScoreAuthor)
	}
	if q.MentionID != uuid.Nil || len(q.mentionUserTerms()) > 0 || len(q.mentionAuthorTerms()) > 0 {
		result = append(result, ScoreMention)
	}
	if len(q.selectedDocumentTypes()) > 0 {
		result = append(result, ScoreType)
	}
	return result
}

func metadataReason(item StructuredMetadataCriterion) string {
	switch item.Criterion {
	case ScoreAuthor:
		if item.Status == "verified" {
			return "confirmed_permitted_author"
		}
		return "author_evidence_unknown"
	case ScoreMention:
		if item.Status == "verified" {
			return "confirmed_permitted_mention"
		}
		return "mention_evidence_unknown"
	case ScoreType:
		if item.Status == "verified" {
			return "document_type_match"
		}
		if item.Status == "not_matched" {
			return "document_type_nonmatch"
		}
		return "document_type_unknown"
	case ScoreDate:
		if item.Status == "verified" {
			return "stored_date_match"
		}
		if item.Status == "near" {
			return "stored_date_near"
		}
		if item.Status == "not_matched" {
			return "stored_date_nonmatch"
		}
		return "stored_date_unknown"
	}
	return "criterion_unknown"
}
