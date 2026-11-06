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

const DateReviewVersion = "discovery-date-review-v1"

var ErrInvalidDateReview = errors.New("invalid Discovery date review")
var ErrStaleDateReview = errors.New("Discovery date review reference expired")

type DateReviewRequest struct {
	Query         string `json:"query"`
	ReferenceDate string `json:"reference_date"`
	Phrase        string `json:"phrase"`
	Decision      string `json:"decision"` // accept or reject; no retrieval is performed
}

type DateReviewResult struct {
	ReviewVersion     string               `json:"review_version"`
	ReferenceDate     string               `json:"reference_date"`
	Decision          string               `json:"decision"`
	Proposal          ResolvedRelativeDate `json:"proposal"`
	SelectedDate      *DateIntent          `json:"selected_date"` // nil when rejected; never a search filter
	CriterionCoverage string               `json:"criterion_coverage"`
	SearchReady       bool                 `json:"search_ready"`
}

// ParseDateReviewRequest rejects duplicate and unknown fields, even when the
// user supplies a syntactically valid JSON object. A client cannot submit
// resolved calendar bounds or a Person ID as part of a date review.
func ParseDateReviewRequest(data []byte) (DateReviewRequest, error) {
	if len(data) == 0 || len(data) > 1024 || !utf8.Valid(data) {
		return DateReviewRequest{}, ErrInvalidDateReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 4 {
		return DateReviewRequest{}, ErrInvalidDateReview
	}
	for _, key := range []string{"query", "reference_date", "phrase", "decision"} {
		if !keys[key] {
			return DateReviewRequest{}, ErrInvalidDateReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var input DateReviewRequest
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		!validText(input.Query, 200) || input.Query == "" ||
		!validText(input.Phrase, 80) || input.Phrase == "" ||
		!quotedNameInQuery(input.Query, input.Phrase) ||
		(input.Decision != "accept" && input.Decision != "reject") {
		return DateReviewRequest{}, ErrInvalidDateReview
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	if err != nil || day.Year() < 3 || day.Format("2006-01-02") != input.ReferenceDate {
		return DateReviewRequest{}, ErrInvalidDateReview
	}
	if _, err := ResolveRelativeDate(input.Phrase, day); err != nil {
		return DateReviewRequest{}, ErrInvalidDateReview
	}
	return input, nil
}

// ReviewDate re-derives the suggestion from the quoted source phrase and the
// original UTC date. Without a durable preview token, reviews crossing a UTC
// day boundary fail closed and must be reinterpreted. This never persists an
// edit, calls a model, resolves a Person, or authorizes search.
func (s Service) ReviewDate(_ context.Context, userID uuid.UUID, input DateReviewRequest) (DateReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil {
		return DateReviewResult{}, ErrInvalidDateReview
	}
	// Revalidate even if a caller bypassed the HTTP parser.
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.Phrase, 80) || !quotedNameInQuery(input.Query, input.Phrase) ||
		(input.Decision != "accept" && input.Decision != "reject") {
		return DateReviewResult{}, ErrInvalidDateReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Year() < 3 || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return DateReviewResult{}, ErrStaleDateReview
	}
	proposal, err := ResolveRelativeDate(input.Phrase, now)
	if err != nil {
		return DateReviewResult{}, ErrInvalidDateReview
	}
	result := DateReviewResult{ReviewVersion: DateReviewVersion, ReferenceDate: input.ReferenceDate,
		Decision: input.Decision, Proposal: proposal, CriterionCoverage: "unverified", SearchReady: false}
	if input.Decision == "accept" {
		date := proposal.Intent
		result.SelectedDate = &date
	}
	return result, nil
}
