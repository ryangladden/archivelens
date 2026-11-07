package discovery

import (
	"reflect"
	"time"
)

// These criteria are retained only to disclose partial retrieval honestly.
// A relative proposal is rederived from the frozen UTC reference and remains
// display-only until the user explicitly submits validated absolute bounds.
func validateUnservedStructuredIntent(q StructuredWindowRequest) error {
	if q.UnservedSemantic != "" && !validText(q.UnservedSemantic, 200) {
		return ErrInvalidCandidate
	}
	if q.UnservedRelative == nil {
		return nil
	}
	relative := q.UnservedRelative
	date, err := time.Parse("2006-01-02", relative.ReferenceDate)
	if err != nil || date.Year() < 3 || date.Format("2006-01-02") != relative.ReferenceDate {
		return ErrInvalidCandidate
	}
	resolved, err := ResolveRelativeDate(relative.Phrase, date)
	if err != nil || !reflect.DeepEqual(resolved, *relative) {
		return ErrInvalidCandidate
	}
	if q.Metadata != nil && q.Metadata.Date != nil || q.Taxonomy != nil && q.Taxonomy.Date != nil {
		return ErrInvalidCandidate
	}
	return nil
}
