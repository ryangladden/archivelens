package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRelativePreviewUsesFrozenUTCQueryDateWithoutInventingFilter(t *testing.T) {
	parsed := sample()
	parsed.Interpretation.Author = nil
	parsed.Interpretation.Mentioned = nil
	parsed.Interpretation.Emotions = nil
	parsed.Interpretation.Date = nil
	parsed.Interpretation.UnresolvedTimePhrases = []string{"last year", "last month"}
	parser := &parserStub{result: parsed}
	fixed := time.Date(2026, time.November, 6, 23, 59, 0, 0, time.UTC)
	result, err := (Service{Parser: parser, Persons: &personStub{}, Now: func() time.Time { return fixed }}).
		Interpret(context.Background(), uuid.New(), "letters from last year and last month")
	if err != nil || parser.reference != "2026-11-06" || result.ReferenceDate != parser.reference ||
		result.Interpretation.Date != nil || !result.ClarificationRequired || result.SearchReady ||
		len(result.ResolvedTimeSuggestions) != 2 {
		t.Fatal("relative suggestions became an unreviewed date filter or changed reference", err)
	}
	year, month := result.ResolvedTimeSuggestions[0], result.ResolvedTimeSuggestions[1]
	if year.CalendarVersion != RelativeCalendarVersion ||
		year.ReferenceDate != "2026-11-06" || year.CalendarPeriod != "2025" ||
		*year.Intent.After != "2024" || *year.Intent.Before != "2026" ||
		month.ReferenceDate != "2026-11-06" || month.CalendarPeriod != "2026-10" ||
		*month.Intent.After != "2026-09-30" ||
		*month.Intent.Before != "2026-11-01" {
		t.Fatal("last year/month did not resolve against the captured UTC date")
	}
	parsed.Interpretation.UnresolvedTimePhrases = []string{"last winter"}
	result, err = (Service{Parser: &parserStub{result: parsed}, Persons: &personStub{},
		Now: func() time.Time { return fixed }}).Interpret(context.Background(), uuid.New(), "letters from last winter")
	if err != nil || len(result.ResolvedTimeSuggestions) != 0 || !result.ClarificationRequired ||
		result.Interpretation.Date != nil {
		t.Fatal("ambiguous season was guessed as a calendar interval", err)
	}
}
