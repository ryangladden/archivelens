package discovery

import "time"

// structuredHardDateBounds uses the same exclusive boundary convention as
// EvaluateDate. Current persisted document dates have day precision; missing
// dates cannot prove a hard criterion. Soft dates never exclude candidates.
func structuredHardDateBounds(intent *DateIntent) (bool, *time.Time, *time.Time, error) {
	if intent == nil {
		return false, nil, nil, nil
	}
	if !validDateIntent(*intent) {
		return false, nil, nil, ErrInvalidCandidate
	}
	if !intent.Hard {
		return false, nil, nil, nil
	}
	var before, after *time.Time
	if intent.Before != nil {
		bound := dateBoundary(*intent.Before, false)
		before = &bound
	}
	if intent.After != nil {
		bound := dateBoundary(*intent.After, true)
		after = &bound
	}
	return true, before, after, nil
}

// EvaluateStoredDate never guesses a partial date from a missing day. The
// caller must supply authorized stored metadata, not a model-proposed date.
func EvaluateStoredDate(intent *DateIntent, stored *time.Time) (DateMatch, error) {
	if stored == nil {
		return EvaluateDate(intent, nil)
	}
	interval, err := ParseDocumentDate(stored.UTC().Format("2006-01-02"))
	if err != nil {
		return DateMatch{}, err
	}
	return EvaluateDate(intent, &interval)
}
