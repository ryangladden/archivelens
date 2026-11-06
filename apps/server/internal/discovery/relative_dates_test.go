package discovery

import (
	"errors"
	"testing"
	"time"
)

func TestRelativeDateUsesExplicitUTCReferenceAndStrictBounds(t *testing.T) {
	reference := time.Date(2026, time.November, 6, 23, 30, 0, 0, time.FixedZone("west", -7*3600))
	result, err := ResolveRelativeDate("last year", reference)
	if err != nil || result.ReferenceDate != "2026-11-07" ||
		*result.Intent.After != "2024" || *result.Intent.Before != "2026" || result.Intent.Hard {
		t.Fatalf("last year used an implicit local clock: %#v %v", result, err)
	}
	inside, _ := ParseDocumentDate("2025")
	match, err := EvaluateDate(&result.Intent, &inside)
	if err != nil || match.Status != "verified" || !match.Eligible {
		t.Fatal("last-year calendar interval does not include 2025", err)
	}
	outside, _ := ParseDocumentDate("2026-01-01")
	match, err = EvaluateDate(&result.Intent, &outside)
	if err != nil || match.Status == "verified" {
		t.Fatal("last year included the current year", err)
	}
}

func TestLastMonthWorksAcrossYearAndLeapDay(t *testing.T) {
	cases := []struct{ reference, after, before, inside string }{
		{"2026-01-15", "2025-11-30", "2026-01-01", "2025-12-31"},
		{"2024-03-01", "2024-01-31", "2024-03-01", "2024-02-29"},
	}
	for _, tc := range cases {
		reference, _ := time.Parse("2006-01-02", tc.reference)
		result, err := ResolveRelativeDate("last month", reference)
		if err != nil || *result.Intent.After != tc.after || *result.Intent.Before != tc.before {
			t.Fatalf("calendar month resolution failed: %#v %v", result, err)
		}
		date, _ := ParseDocumentDate(tc.inside)
		match, err := EvaluateDate(&result.Intent, &date)
		if err != nil || match.Status != "verified" {
			t.Fatalf("month lost its final day: %#v %v", match, err)
		}
	}
}

func TestAmbiguousRelativeDatesNeverBecomeFilters(t *testing.T) {
	for _, phrase := range []string{"last summer", "recently", "next spring", "last fiscal year", ""} {
		if _, err := ResolveRelativeDate(phrase, time.Now()); !errors.Is(err, ErrUnresolvedRelativeDate) {
			t.Fatalf("guessed ambiguous phrase %q", phrase)
		}
	}
	if _, err := ResolveRelativeDate("last year", time.Time{}); !errors.Is(err, ErrUnresolvedRelativeDate) {
		t.Fatal("missing reference clock accepted")
	}
}
