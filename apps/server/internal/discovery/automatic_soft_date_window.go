package discovery

import "github.com/google/uuid"

// AutomaticDateCheck is a current, permission-scoped assessment of a document
// already in the bounded internal result window. It is NOT a complete archive
// existence test and can never authorize the five-calendar-year fallback.
type AutomaticDateCheck struct {
	DocumentID uuid.UUID
	Status     string // verified, near, unknown; year precision may straddle a bound
}

func cloneAutomaticDate(date *DateIntent) *DateIntent {
	if date == nil {
		return nil
	}
	copyDate := *date
	if date.Before != nil {
		before := *date.Before
		copyDate.Before = &before
	}
	if date.After != nil {
		after := *date.After
		copyDate.After = &after
	}
	return &copyDate
}

func setAutomaticWindowDateChecks(out *AutomaticTopicWindow, intent *DateIntent, evidence []StructuredEvidence) error {
	if intent == nil {
		return nil
	}
	byID := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range evidence {
		if doc.DocumentID == uuid.Nil || byID[doc.DocumentID].DocumentID != uuid.Nil {
			return ErrStructuredEvidenceChanged
		}
		byID[doc.DocumentID] = doc
	}
	checks := make([]AutomaticDateCheck, 0, len(out.Items))
	for _, item := range out.Items {
		id := item.Candidate.DocumentID
		doc, ok := byID[id]
		if !ok {
			return ErrStructuredEvidenceChanged
		}
		match, err := EvaluateStoredDateWithPrecision(intent, doc.DocumentDate, doc.DatePrecision)
		if err != nil || !match.Eligible || match.Status != item.Candidate.DateStatus ||
			match.Status != "verified" && match.Status != "near" && match.Status != "unknown" {
			return ErrStructuredEvidenceChanged
		}
		checks = append(checks, AutomaticDateCheck{DocumentID: id, Status: match.Status})
	}
	out.DateChecks = checks
	return nil
}
