package discovery

import "time"

// DocumentDateInterval represents the full range actually known for a stored
// calendar date. The current database has day precision; year precision is
// reserved for an explicitly supported future schema, never invented from a
// missing day. All dates are midnight UTC, inclusive at both ends.
type DocumentDateInterval struct {
	Start     time.Time
	End       time.Time
	Precision string // day or year
}

type DateMatch struct {
	Status   string  // verified, near, unknown, not_matched, not_applicable
	Strength float64 // 1 for verified; bounded <0.5 for near; 0 otherwise
	Eligible bool    // false only for an unprovable or failing hard filter
}

func ParseDocumentDate(value string) (DocumentDateInterval, error) {
	if !validBound(&value) {
		return DocumentDateInterval{}, ErrInvalidScoreInput
	}
	if len(value) == 4 {
		start := dateBoundary(value, false)
		return DocumentDateInterval{Start: start, End: start.AddDate(1, 0, -1), Precision: "year"}, nil
	}
	day := dateBoundary(value, false)
	return DocumentDateInterval{Start: day, End: day, Precision: "day"}, nil
}

// EvaluateDate applies strict/exclusive bounds to known calendar precision.
// A partial date straddling a bound remains unknown; it cannot prove a hard
// match. Date scoring is independent of Person or document permissions.
func EvaluateDate(intent *DateIntent, date *DocumentDateInterval) (DateMatch, error) {
	if intent == nil {
		return DateMatch{Status: "not_applicable", Eligible: true}, nil
	}
	if !validDateIntent(*intent) {
		return DateMatch{}, ErrInvalidScoreInput
	}
	if date == nil {
		return DateMatch{Status: "unknown", Eligible: !intent.Hard}, nil
	}
	if !validInterval(*date) {
		return DateMatch{}, ErrInvalidScoreInput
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
	fullyInside := (before == nil || date.End.Before(*before)) &&
		(after == nil || date.Start.After(*after))
	if fullyInside {
		return DateMatch{Status: "verified", Strength: 1, Eligible: true}, nil
	}
	// Only an interval entirely on the other side of a boundary can be
	// called near. If a year overlaps a bound, it is unknown, not a guessed day.
	var distance int
	outside := false
	if before != nil && !date.Start.Before(*before) {
		distance = calendarDays(*before, date.Start)
		outside = true
	} else if after != nil && !date.End.After(*after) {
		distance = calendarDays(date.End, *after)
		outside = true
	}
	if !outside {
		return DateMatch{Status: "unknown", Eligible: !intent.Hard}, nil
	}
	if intent.Hard {
		return DateMatch{Status: "not_matched", Eligible: false}, nil
	}
	strength, err := DateNearStrength(distance)
	if err != nil {
		return DateMatch{}, err
	}
	return DateMatch{Status: "near", Strength: strength, Eligible: true}, nil
}

func calendarDays(start, end time.Time) int {
	// Date-only UTC values; Unix day numbers avoid time.Duration's ~290-year
	// overflow and preserve monotonicity across the supported calendar range.
	return int(end.Unix()/86400 - start.Unix()/86400)
}

func validInterval(interval DocumentDateInterval) bool {
	if interval.Precision != "day" && interval.Precision != "year" || interval.Start.IsZero() ||
		interval.End.IsZero() || interval.End.Before(interval.Start) ||
		interval.Start.Location() != time.UTC || interval.End.Location() != time.UTC {
		return false
	}
	if !midnight(interval.Start) || !midnight(interval.End) ||
		interval.Start.Year() <= 0 || interval.End.Year() > 9999 {
		return false
	}
	if interval.Precision == "day" {
		return interval.Start.Equal(interval.End)
	}
	return interval.Start.Month() == time.January && interval.Start.Day() == 1 &&
		interval.End.Equal(interval.Start.AddDate(1, 0, -1))
}

func midnight(value time.Time) bool {
	hour, minute, second := value.Clock()
	return hour == 0 && minute == 0 && second == 0 && value.Nanosecond() == 0
}
