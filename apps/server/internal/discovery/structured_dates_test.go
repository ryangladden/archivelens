package discovery

import (
	"errors"
	"testing"
	"time"
)

func TestStructuredDateHardAndSoftPrecision(t *testing.T) {
	before, after := "1970", "1960"
	date := time.Date(1965, 4, 12, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		date     *time.Time
		hard     bool
		status   string
		eligible bool
	}{
		{&date, true, "verified", true},
		{nil, true, "unknown", false},
		{nil, false, "unknown", true},
	} {
		intent := &DateIntent{Before: &before, After: &after, Hard: test.hard}
		got, err := EvaluateStoredDate(intent, test.date)
		if err != nil || got.Status != test.status || got.Eligible != test.eligible {
			t.Fatalf("date evidence: %+v %v", got, err)
		}
	}
	day := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := EvaluateStoredDate(&DateIntent{Before: &before}, &day)
	if err != nil || got.Status != "near" {
		t.Fatalf("exclusive soft bound: %+v %v", got, err)
	}
	got, err = EvaluateStoredDate(&DateIntent{Before: &before, Hard: true}, &day)
	if err != nil || got.Status != "not_matched" || got.Eligible {
		t.Fatalf("hard exclusion: %+v %v", got, err)
	}
	if _, _, _, err = structuredHardDateBounds(&DateIntent{Before: &before, After: &before}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatalf("invalid interval accepted: %v", err)
	}
	year, err := ParseDocumentDate("1965")
	if err != nil || year.Precision != "year" {
		t.Fatal("explicit year precision parsing failed", err)
	}
	got, err = EvaluateDate(&DateIntent{Before: &before}, &year)
	if err != nil || got.Status != "verified" {
		t.Fatalf("explicit year imprecisely compared: %+v %v", got, err)
	}
	storedYear := time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
	overlapping := "1969-10-10"
	got, err = EvaluateStoredDateWithPrecision(&DateIntent{Before: &overlapping, Hard: true}, &storedYear, "year")
	if err != nil || got.Status != "unknown" || got.Eligible {
		t.Fatalf("overlapping year guessed a day: %+v %v", got, err)
	}
	got, err = EvaluateStoredDateWithPrecision(&DateIntent{Before: &before, Hard: true}, &storedYear, "year")
	if err != nil || got.Status != "verified" {
		t.Fatalf("full year excluded incorrectly: %+v %v", got, err)
	}
	if _, err = EvaluateStoredDateWithPrecision(nil, &date, ""); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("unmarked stored day accepted", err)
	}
	if _, err = EvaluateStoredDateWithPrecision(nil, nil, "year"); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("missing stored year accepted", err)
	}
}
