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
	precision := "day"
	if stored == nil {
		precision = ""
	}
	return EvaluateStoredDateWithPrecision(intent, stored, precision)
}

func EvaluateStoredDateWithPrecision(intent *DateIntent, stored *time.Time, precision string) (DateMatch, error) {
	if stored == nil {
		if precision != "" {
			return DateMatch{}, ErrInvalidScoreInput
		}
		return EvaluateDate(intent, nil)
	}
	var value string
	switch precision {
	case "day":
		value = stored.UTC().Format("2006-01-02")
	case "year":
		if stored.UTC().Month() != time.January || stored.UTC().Day() != 1 {
			return DateMatch{}, ErrInvalidScoreInput
		}
		value = stored.UTC().Format("2006")
	default:
		return DateMatch{}, ErrInvalidScoreInput
	}
	interval, err := ParseDocumentDate(value)
	if err != nil {
		return DateMatch{}, err
	}
	return EvaluateDate(intent, &interval)
}
