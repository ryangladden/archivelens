package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDateBoundsReviewRequiresExplicitSupportedExclusiveCalendar(t *testing.T) {
	parser := &parserStub{result: sample()}
	people := &personStub{}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC) }}
	input := DateBoundsReviewRequest{Query: "letters", ReferenceDate: "2026-11-06",
		After: "1969", Before: "1971", Hard: true, ConfirmUserEdit: true}
	result, err := service.ReviewDateBounds(context.Background(), uuid.New(), input)
	if err != nil || result.ReviewVersion != DateBoundsReviewVersion || result.Origin != "user_edit" ||
		result.SelectedDate.After == nil || *result.SelectedDate.After != "1969" ||
		result.SelectedDate.Before == nil || *result.SelectedDate.Before != "1971" ||
		!result.SelectedDate.Hard || result.CriterionCoverage != "unverified" ||
		result.SearchReady || parser.called != 0 || len(people.names) != 0 || len(people.selected) != 0 {
		t.Fatal("user calendar edit was replaced with a model or applied filter", err)
	}
	// Day precision and a soft, one-sided filter are also explicit user choices.
	input.After, input.Before, input.Hard = "", "1970-01-02", false
	result, err = service.ReviewDateBounds(context.Background(), uuid.New(), input)
	if err != nil || result.SelectedDate.After != nil || result.SelectedDate.Before == nil ||
		*result.SelectedDate.Before != "1970-01-02" || result.SelectedDate.Hard {
		t.Fatal("user's explicit soft one-sided bound was changed", err)
	}
	for _, tc := range []struct{ before, after string }{
		{"", ""}, {"1970", "1970"}, {"1970-01-02", "1970-01-01"},
		{"0001", ""}, {"0001-01-01", ""}, {"", "9999"}, {"", "9999-12-31"},
		{"1970-02-30", ""}, {"1970-1-01", ""}, {"last winter", ""},
	} {
		input.Before, input.After = tc.before, tc.after
		if _, err := service.ReviewDateBounds(context.Background(), uuid.New(), input); !errors.Is(err, ErrInvalidDateBoundsReview) {
			t.Fatal("unsupported, empty or impossible date interval accepted")
		}
	}
	input.Before, input.After = "1970", ""
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.ReviewDateBounds(context.Background(), uuid.New(), input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("date correction silently changed the captured reference")
	}
}

func TestDateBoundsReviewRejectsClientInjectedFieldsAndAmbiguousJSON(t *testing.T) {
	valid := `{"query":"letters","reference_date":"2026-11-06","before":"1970","after":"","hard":false,"confirm_user_edit":true}`
	if _, err := ParseDateBoundsReviewRequest([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`, `[]`, strings.Replace(valid, `"before":"1970"`, `"before":null`, 1),
		strings.Replace(valid, `"after":""`, `"after":"last month"`, 1),
		strings.Replace(valid, `"hard":false`, `"hard":null`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"model":"private"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"selected_date":{"before":"1970"}`, 1),
		strings.Replace(valid, `"before":"1970"`, `"before":"1970","Before":"1950"`, 1),
		strings.Replace(valid, `"reference_date":"2026-11-06"`, `"reference_date":"2026-11-6"`, 1),
		valid + strings.Repeat("x", 2048),
	} {
		if _, err := ParseDateBoundsReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidDateBoundsReview) {
			t.Fatal("unsafe date edit input accepted")
		}
	}
}
