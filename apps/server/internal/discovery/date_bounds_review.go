package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const DateBoundsReviewVersion = "discovery-date-bounds-review-v1"

var ErrInvalidDateBoundsReview = errors.New("invalid Discovery date bounds review")

// The user explicitly supplies calendar bounds and chooses hard versus soft.
// Empty strings mean no bound; there is no model date or client-supplied
// selected_date object to trust. Both fields are required so clearing a bound
// cannot be mistaken for retaining the worker's previous proposal.
type DateBoundsReviewRequest struct {
	Query           string `json:"query"`
	ReferenceDate   string `json:"reference_date"`
	Before          string `json:"before"`
	After           string `json:"after"`
	Hard            bool   `json:"hard"`
	ConfirmUserEdit bool   `json:"confirm_user_edit"`
}

type DateBoundsReviewResult struct {
	ReviewVersion     string     `json:"review_version"`
	ReferenceDate     string     `json:"reference_date"`
	Origin            string     `json:"origin"`
	SelectedDate      DateIntent `json:"selected_date"` // user intent only, never an applied filter
	CriterionCoverage string     `json:"criterion_coverage"`
	SearchReady       bool       `json:"search_ready"`
}

func dateBoundsIntent(input DateBoundsReviewRequest) DateIntent {
	result := DateIntent{Hard: input.Hard}
	if input.Before != "" {
		before := input.Before
		result.Before = &before
	}
	if input.After != "" {
		after := input.After
		result.After = &after
	}
	return result
}

func validDateBoundsReview(input DateBoundsReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" || !input.ConfirmUserEdit ||
		!validText(input.Before, 10) || !validText(input.After, 10) {
		return false
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	if err != nil || day.Year() < 3 || day.Format("2006-01-02") != input.ReferenceDate {
		return false
	}
	intent := dateBoundsIntent(input)
	if !validDateIntent(intent) {
		return false
	}
	// A one-sided bound can also exclude every supported calendar day.
	first := time.Date(1, time.January, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)
	if intent.After != nil {
		candidate := dateBoundary(*intent.After, true).AddDate(0, 0, 1)
		if candidate.After(last) {
			return false
		}
	}
	if intent.Before != nil {
		candidate := dateBoundary(*intent.Before, false).AddDate(0, 0, -1)
		if candidate.Before(first) {
			return false
		}
	}
	return true
}

// ParseDateBoundsReviewRequest rejects ambiguous/unknown fields, nulls,
// duplicate keys, Person IDs, model provenance and free-form date phrases.
func ParseDateBoundsReviewRequest(data []byte) (DateBoundsReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return DateBoundsReviewRequest{}, ErrInvalidDateBoundsReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 6 {
		return DateBoundsReviewRequest{}, ErrInvalidDateBoundsReview
	}
	for _, key := range []string{"query", "reference_date", "before", "after", "hard", "confirm_user_edit"} {
		if !keys[key] {
			return DateBoundsReviewRequest{}, ErrInvalidDateBoundsReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string `json:"query"`
		ReferenceDate   *string `json:"reference_date"`
		Before          *string `json:"before"`
		After           *string `json:"after"`
		Hard            *bool   `json:"hard"`
		ConfirmUserEdit *bool   `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.Before == nil ||
		fields.After == nil || fields.Hard == nil || fields.ConfirmUserEdit == nil {
		return DateBoundsReviewRequest{}, ErrInvalidDateBoundsReview
	}
	input := DateBoundsReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		Before: *fields.Before, After: *fields.After, Hard: *fields.Hard, ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validDateBoundsReview(input) {
		return DateBoundsReviewRequest{}, ErrInvalidDateBoundsReview
	}
	return input, nil
}

// ReviewDateBounds returns an explicit user edit only. It neither derives a
// relative period nor persists, searches, or reuses a model's date proposal.
func (s Service) ReviewDateBounds(_ context.Context, userID uuid.UUID, input DateBoundsReviewRequest) (DateBoundsReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validDateBoundsReview(input) {
		return DateBoundsReviewResult{}, ErrInvalidDateBoundsReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return DateBoundsReviewResult{}, ErrStaleDateReview
	}
	return DateBoundsReviewResult{ReviewVersion: DateBoundsReviewVersion,
		ReferenceDate: input.ReferenceDate, Origin: "user_edit", SelectedDate: dateBoundsIntent(input),
		CriterionCoverage: "unverified", SearchReady: false}, nil
}
