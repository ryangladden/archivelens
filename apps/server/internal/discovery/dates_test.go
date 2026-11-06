package discovery

import (
	"errors"
	"testing"
)

func TestDateBoundaryPrecisionAndSoftVsHard(t *testing.T) {
	cases := []struct {
		name, before, after, stored, wantStatus string
		hard, eligible                          bool
	}{
		{"year before", "1970", "", "1969", "verified", false, true},
		{"boundary day near", "1970", "", "1970-01-01", "near", false, true},
		{"year later near", "1970", "", "1971-01-01", "near", false, true},
		{"year outside", "1970", "", "1970", "near", false, true},
		{"hard boundary excluded", "1970", "", "1970-01-01", "not_matched", true, false},
		{"year after", "", "1969", "1970", "verified", true, true},
		{"after year boundary", "", "1969", "1969-12-31", "not_matched", true, false},
		{"day between exclusive bounds", "1970-01-02", "1969-12-31", "1970-01-01", "verified", true, true},
		{"year between exclusive bounds", "1971", "1969", "1970", "verified", true, true},
		{"partial year straddles before day", "1970-06-01", "", "1970", "unknown", false, true},
		{"hard partial year excluded", "1970-06-01", "", "1970", "unknown", true, false},
		{"partial year straddles after day", "", "1970-06-01", "1970", "unknown", true, false},
	}
	var nearBoundary, nearYear float64
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			date, err := ParseDocumentDate(tc.stored)
			if err != nil {
				t.Fatal(err)
			}
			intent := DateIntent{Hard: tc.hard}
			if tc.before != "" {
				intent.Before = &tc.before
			}
			if tc.after != "" {
				intent.After = &tc.after
			}
			got, err := EvaluateDate(&intent, &date)
			if err != nil || got.Status != tc.wantStatus || got.Eligible != tc.eligible ||
				(got.Status == "verified" && got.Strength != 1) ||
				(got.Status == "unknown" && got.Strength != 0) {
				t.Fatalf("date match %#v: got %#v, %v", tc, got, err)
			}
			if tc.name == "boundary day near" {
				nearBoundary = got.Strength
			}
			if tc.name == "year later near" {
				nearYear = got.Strength
			}
		})
	}
	if !(nearBoundary > nearYear && nearBoundary < 0.5 && nearYear > 0) {
		t.Fatal("soft date proximity did not fall with distance")
	}
}

func TestDateMissingOrUnsupportedNeverBecomesHardMatch(t *testing.T) {
	before := "1970"
	for _, hard := range []bool{false, true} {
		got, err := EvaluateDate(&DateIntent{Before: &before, Hard: hard}, nil)
		if err != nil || got.Status != "unknown" || got.Eligible == hard || got.Strength != 0 {
			t.Fatal("missing date received a proven match", got, err)
		}
	}
	got, err := EvaluateDate(nil, nil)
	if err != nil || got.Status != "not_applicable" || !got.Eligible {
		t.Fatal("unrequested date became a filter", err)
	}
	for _, invalid := range []string{"0000", "1970-99-01", "1970-1-01", "an invented day"} {
		if _, err := ParseDocumentDate(invalid); !errors.Is(err, ErrInvalidScoreInput) {
			t.Fatalf("invalid date %q accepted", invalid)
		}
	}
	if _, err := EvaluateDate(&DateIntent{}, nil); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("empty date intent accepted")
	}
	bad := "1969"
	if _, err := EvaluateDate(&DateIntent{Before: &before, After: &bad}, nil); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("range with no matching calendar day accepted")
	}
}
