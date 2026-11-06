package discovery

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrUnresolvedRelativeDate = errors.New("relative Discovery date requires clarification")

type ResolvedRelativeDate struct {
	Phrase        string     `json:"phrase"`
	ReferenceDate string     `json:"reference_date"` // YYYY-MM-DD; explicit UTC date used for conversion
	Intent        DateIntent `json:"intent"`
}

// ResolveRelativeDate is a narrow, deterministic calendar contract. It does
// not interpret free-form model text or guess a timezone, season, or hemisphere.
// The server supplies one captured UTC reference date per search; a saved open
// or cursor must reuse that same date rather than call this function again.
func ResolveRelativeDate(phrase string, reference time.Time) (ResolvedRelativeDate, error) {
	if reference.IsZero() {
		return ResolvedRelativeDate{}, ErrUnresolvedRelativeDate
	}
	day := reference.UTC()
	if day.Year() < 3 || day.Year() > 9999 {
		return ResolvedRelativeDate{}, ErrUnresolvedRelativeDate
	}
	result := ResolvedRelativeDate{Phrase: phrase, ReferenceDate: day.Format("2006-01-02")}
	switch strings.ToLower(strings.TrimSpace(phrase)) {
	case "last year":
		// after YYYY excludes that entire year; before YYYY excludes its
		// first day and everything later. Together they include last year.
		after := fmt.Sprintf("%04d", day.Year()-2)
		before := fmt.Sprintf("%04d", day.Year())
		result.Intent = DateIntent{After: &after, Before: &before}
	case "last month":
		start := time.Date(day.Year(), day.Month()-1, 1, 0, 0, 0, 0, time.UTC)
		if start.Year() < 2 { // exclusive day lower bound must stay supported
			return ResolvedRelativeDate{}, ErrUnresolvedRelativeDate
		}
		after := start.AddDate(0, 0, -1).Format("2006-01-02")
		before := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		result.Intent = DateIntent{After: &after, Before: &before}
	default:
		return ResolvedRelativeDate{}, ErrUnresolvedRelativeDate
	}
	if !validDateIntent(result.Intent) {
		return ResolvedRelativeDate{}, ErrUnresolvedRelativeDate
	}
	return result, nil
}
