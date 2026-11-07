package discovery

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/google/uuid"
)

// StructuredPreparedDelivery is an internal, bounded handoff, NOT an HTTP
// response, score, or revocation-proof snapshot. An HTTP route still needs an
// explicit response-time authorization/transaction contract. No Person names
// or unbounded source text are included.
type StructuredPreparedDelivery struct {
	Documents                 []StructuredPreparedDocument
	CandidateLimited          bool
	MetadataUnavailable       bool
	ClassificationUnavailable bool
}

type StructuredPreparedDocument struct {
	DocumentID            uuid.UUID
	Title                 string
	DocumentType          string
	DocumentDate          *time.Time
	DatePrecision         string
	Criteria              []StructuredCriterionExplanation
	Passages              []StructuredPassageText
	PageCoverage          PageCoverage
	PassagePreviewLimited bool
}

// PrepareStructuredDelivery loads only checked current segment excerpts, then
// independently repeats document/Person, selected-alias, complete-run and
// passage checks. A source failure is retained as unavailable. On any change
// no part of the assembled delivery escapes. This method does not promise an
// atomic response under a revocation committed after its last check.
func (s StructuredWindowStores) PrepareStructuredDelivery(ctx context.Context, user uuid.UUID, q StructuredWindowRequest, w StructuredWindow) (StructuredPreparedDelivery, error) {
	if user == uuid.Nil {
		return StructuredPreparedDelivery{}, ErrInvalidCandidate
	}
	explained, err := ExplainStructuredWindow(q, w)
	if err != nil {
		return StructuredPreparedDelivery{}, err
	}
	expected := make([]ClassifiedSegment, 0, len(w.Passages)*maxClassifiedSegmentsPerDocument)
	for _, doc := range w.Passages {
		expected = append(expected, doc.Segments...)
	}
	texts := []StructuredPassageText{}
	if len(expected) > 0 {
		if s.PassageText == nil {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceUnavailable
		}
		texts, err = s.PassageText.LoadStructuredPassageTexts(ctx, user, expected)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		if err = validateStructuredPassageTexts(expected, texts); err != nil {
			return StructuredPreparedDelivery{}, err
		}
	}
	ids := make([]uuid.UUID, 0, len(w.Evidence))
	for _, item := range w.Evidence {
		ids = append(ids, item.DocumentID)
	}
	if len(ids) > 0 {
		if s.Revalidator == nil {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceUnavailable
		}
		if err = s.Revalidator.RevalidateStructuredEvidence(ctx, user, w.Evidence); err != nil {
			return StructuredPreparedDelivery{}, err
		}
	}
	if err = s.recheckAllSelectedPersons(ctx, user, q); err != nil {
		return StructuredPreparedDelivery{}, err
	}
	if q.Taxonomy != nil && !w.ClassificationUnavailable && len(ids) > 0 {
		if s.Status == nil || s.Criteria == nil || s.Segments == nil {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceUnavailable
		}
		query := ClassificationEvidenceQuery{DocumentIDs: ids, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes}
		status, err := s.Status.LoadClassificationStatus(ctx, user, query)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		byID := map[uuid.UUID]string{}
		expectedStatus := map[uuid.UUID]string{}
		for _, item := range w.Classification {
			expectedStatus[item.DocumentID] = item.Status
		}
		for _, item := range status {
			if byID[item.DocumentID] != "" || expectedStatus[item.DocumentID] == "" {
				return StructuredPreparedDelivery{}, ErrStructuredEvidenceChanged
			}
			byID[item.DocumentID] = item.Status
		}
		if len(byID) != len(expectedStatus) || !reflect.DeepEqual(byID, expectedStatus) {
			return StructuredPreparedDelivery{}, fmt.Errorf("classification status recheck: %w", ErrStructuredEvidenceChanged)
		}
		criteria, err := s.Criteria.LoadClassificationCriteria(ctx, user, query)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		checked, err := checkClassificationCriteria(ids, *q.Taxonomy, byID, criteria)
		if err != nil || !sameClassificationCriteria(checked, w.Criteria) {
			return StructuredPreparedDelivery{}, fmt.Errorf("classification criteria recheck: %w", ErrStructuredEvidenceChanged)
		}
		passages, err := s.Segments.LoadClassifiedEvidence(ctx, user, query)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		checkedPassages, err := checkClassifiedPassages(checked, status, passages)
		if err != nil || !reflect.DeepEqual(checkedPassages, w.Passages) {
			return StructuredPreparedDelivery{}, fmt.Errorf("classified passages recheck: %w", ErrStructuredEvidenceChanged)
		}
	}
	// Repeat identity/revision checks after all classification reads. Like
	// any ordinary HTTP response, this is not a lock against later commits.
	if len(ids) > 0 {
		if err = s.Revalidator.RevalidateStructuredEvidence(ctx, user, w.Evidence); err != nil {
			return StructuredPreparedDelivery{}, err
		}
	}
	if err = s.recheckAllSelectedPersons(ctx, user, q); err != nil {
		return StructuredPreparedDelivery{}, err
	}
	if len(expected) > 0 {
		current, err := s.PassageText.LoadStructuredPassageTexts(ctx, user, expected)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		if err = validateStructuredPassageTexts(expected, current); err != nil || !reflect.DeepEqual(texts, current) {
			return StructuredPreparedDelivery{}, fmt.Errorf("passage text recheck: %w", ErrStructuredEvidenceChanged)
		}
	}
	// The final source reads must follow excerpt construction: a Person alias
	// can be revoked while pages are read, or a complete run can be superseded.
	if q.Taxonomy != nil && !w.ClassificationUnavailable && len(ids) > 0 {
		query := ClassificationEvidenceQuery{DocumentIDs: ids, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes}
		status, err := s.Status.LoadClassificationStatus(ctx, user, query)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		byID := map[uuid.UUID]string{}
		expectedStatus := map[uuid.UUID]string{}
		for _, item := range w.Classification {
			expectedStatus[item.DocumentID] = item.Status
		}
		for _, item := range status {
			if byID[item.DocumentID] != "" || expectedStatus[item.DocumentID] == "" {
				return StructuredPreparedDelivery{}, ErrStructuredEvidenceChanged
			}
			byID[item.DocumentID] = item.Status
		}
		if len(byID) != len(expectedStatus) || !reflect.DeepEqual(byID, expectedStatus) {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceChanged
		}
		criteria, err := s.Criteria.LoadClassificationCriteria(ctx, user, query)
		if err != nil {
			return StructuredPreparedDelivery{}, err
		}
		checked, err := checkClassificationCriteria(ids, *q.Taxonomy, byID, criteria)
		if err != nil || !sameClassificationCriteria(checked, w.Criteria) {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceChanged
		}
	}
	if len(ids) > 0 {
		if err := s.Revalidator.RevalidateStructuredEvidence(ctx, user, w.Evidence); err != nil {
			return StructuredPreparedDelivery{}, err
		}
	}
	if err := s.recheckAllSelectedPersons(ctx, user, q); err != nil {
		return StructuredPreparedDelivery{}, err
	}
	byDocument := map[uuid.UUID][]StructuredPassageText{}
	metadata := map[uuid.UUID]StructuredEvidence{}
	for _, e := range w.Evidence {
		metadata[e.DocumentID] = e
	}
	for _, item := range texts {
		byDocument[item.DocumentID] = append(byDocument[item.DocumentID], item)
	}
	result := StructuredPreparedDelivery{Documents: make([]StructuredPreparedDocument, 0, len(explained.Documents)), CandidateLimited: explained.CandidateLimited,
		MetadataUnavailable: explained.MetadataUnavailable, ClassificationUnavailable: explained.ClassificationUnavailable}
	for _, doc := range explained.Documents {
		passages := byDocument[doc.DocumentID]
		if passages == nil {
			passages = []StructuredPassageText{}
		}
		pages := make([][]int, 0, len(passages))
		pageLimited := false
		for _, passage := range passages {
			pages = append(pages, passage.Pages)
			pageLimited = pageLimited || passage.PagesLimited
		}
		coverage, err := SummarizeMatchingPages(pages)
		if err != nil {
			return StructuredPreparedDelivery{}, ErrStructuredEvidenceChanged
		}
		coverage.Truncated = coverage.Truncated || pageLimited
		e := metadata[doc.DocumentID]
		result.Documents = append(result.Documents, StructuredPreparedDocument{DocumentID: doc.DocumentID, Title: e.Title, DocumentType: e.DocumentType, DocumentDate: e.DocumentDate, DatePrecision: e.DatePrecision, Criteria: doc.Criteria, Passages: passages,
			PageCoverage: coverage, PassagePreviewLimited: doc.PassagePreviewLimited})
	}
	return result, nil
}

func validateStructuredPassageTexts(expected []ClassifiedSegment, texts []StructuredPassageText) error {
	if len(expected) != len(texts) {
		return ErrStructuredEvidenceChanged
	}
	for index, item := range texts {
		if item.DocumentID != expected[index].DocumentID || item.SegmentID != expected[index].SegmentID || item.Snippet == "" ||
			len([]rune(item.Snippet)) > MaxStructuredSnippetRunes+1 || len(item.Pages) > MaxMatchingPages {
			return ErrStructuredEvidenceChanged
		}
		previous := 0
		for _, page := range item.Pages {
			if page <= previous {
				return ErrStructuredEvidenceChanged
			}
			previous = page
		}
	}
	return nil
}
