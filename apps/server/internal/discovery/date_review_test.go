package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDateReviewAcceptRejectAndExpiredReferenceNeverSearch(t *testing.T) {
	parser := &parserStub{result: sample()}
	people := &personStub{}
	fixed := time.Date(2026, time.November, 6, 23, 59, 0, 0, time.UTC)
	service := Service{Parser: parser, Persons: people, Now: func() time.Time { return fixed }}
	input, err := ParseDateReviewRequest([]byte(`{"query":"letters from last month","reference_date":"2026-11-06","phrase":"last month","decision":"accept"}`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.ReviewDate(context.Background(), uuid.New(), input)
	if err != nil || result.ReviewVersion != DateReviewVersion || result.CriterionCoverage != "unverified" ||
		result.SearchReady || result.SelectedDate == nil || result.Proposal.CalendarPeriod != "2026-10" ||
		*result.SelectedDate.After != "2026-09-30" || *result.SelectedDate.Before != "2026-11-01" ||
		parser.called != 0 || len(people.names) != 0 {
		t.Fatal("date acceptance called a model/Person resolver or became search-ready", err)
	}
	input.Decision = "reject"
	rejected, err := service.ReviewDate(context.Background(), uuid.New(), input)
	if err != nil || rejected.SelectedDate != nil || rejected.Proposal.CalendarPeriod != "2026-10" || rejected.SearchReady {
		t.Fatal("rejected date still selected a calendar filter", err)
	}
	service.Now = func() time.Time { return fixed.Add(2 * time.Minute) }
	if _, err := service.ReviewDate(context.Background(), uuid.New(), input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("old UTC reference silently reinterpreted after day rollover")
	}
}

func TestDateReviewRejectsUnquotedGuessedOrInjectedInputs(t *testing.T) {
	for _, body := range []string{
		`{}`, `[]`, `{"query":"letters from last month","reference_date":"2026-11-06","phrase":"last year","decision":"accept"}`,
		`{"query":"letters from last winter","reference_date":"2026-11-06","phrase":"last winter","decision":"accept"}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","decision":"accept","date":{"before":"2027"}}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","decision":"accept","person_id":"private"}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","phrase":"last month","decision":"accept"}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","decision":"maybe"}`,
		`{"query":"letters from last year","reference_date":"2026-11-6","phrase":"last year","decision":"accept"}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","decision":"accept"}{}`,
		`{"query":"letters from last year","reference_date":"2026-11-06","phrase":"last year","decision":"accept","pad":"` + strings.Repeat("x", 1024) + `"}`,
	} {
		if _, err := ParseDateReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidDateReview) {
			t.Fatal("unsafe client-supplied date review accepted")
		}
	}
	service := Service{Parser: &parserStub{}, Persons: &personStub{}, Now: func() time.Time {
		return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC)
	}}
	if _, err := service.ReviewDate(context.Background(), uuid.New(), DateReviewRequest{
		Query: "letters from last year", ReferenceDate: "2026-11-06", Phrase: "last month", Decision: "accept",
	}); !errors.Is(err, ErrInvalidDateReview) {
		t.Fatal("internal caller bypassed phrase validation")
	}
}
