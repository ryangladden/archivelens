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

const MediumReviewVersion = "discovery-medium-review-v1"

var ErrInvalidMediumReview = errors.New("invalid Discovery medium review")

// This is a user correction of one literal phrase, not a definition of a
// supported medium or an override of a worker warning in another response.
type MediumReviewRequest struct {
	Query           string `json:"query"`
	ReferenceDate   string `json:"reference_date"`
	Phrase          string `json:"phrase"`
	Decision        string `json:"decision"` // unsupported_medium or topic_only
	ConfirmUserEdit bool   `json:"confirm_user_edit"`
}

type MediumReviewResult struct {
	ReviewVersion     string `json:"review_version"`
	ReferenceDate     string `json:"reference_date"`
	Origin            string `json:"origin"`
	Phrase            string `json:"phrase"`
	Decision          string `json:"decision"`
	Status            string `json:"status"` // blocked_unsupported or user_says_topic_only
	CriterionCoverage string `json:"criterion_coverage"`
	SearchReady       bool   `json:"search_ready"`
}

func validMediumReview(input MediumReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.Phrase, 80) || input.Phrase == "" ||
		!quotedNameInQuery(input.Query, input.Phrase) ||
		(input.Decision != "unsupported_medium" && input.Decision != "topic_only") ||
		!input.ConfirmUserEdit {
		return false
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	return err == nil && day.Year() >= 3 && day.Format("2006-01-02") == input.ReferenceDate
}

// ParseMediumReviewRequest accepts no document type, provider provenance,
// Person ID, semantic text or assertion that a medium is searchable.
func ParseMediumReviewRequest(data []byte) (MediumReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return MediumReviewRequest{}, ErrInvalidMediumReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 5 {
		return MediumReviewRequest{}, ErrInvalidMediumReview
	}
	for _, key := range []string{"query", "reference_date", "phrase", "decision", "confirm_user_edit"} {
		if !keys[key] {
			return MediumReviewRequest{}, ErrInvalidMediumReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string `json:"query"`
		ReferenceDate   *string `json:"reference_date"`
		Phrase          *string `json:"phrase"`
		Decision        *string `json:"decision"`
		ConfirmUserEdit *bool   `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.Phrase == nil ||
		fields.Decision == nil || fields.ConfirmUserEdit == nil {
		return MediumReviewRequest{}, ErrInvalidMediumReview
	}
	input := MediumReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		Phrase: *fields.Phrase, Decision: *fields.Decision, ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validMediumReview(input) {
		return MediumReviewRequest{}, ErrInvalidMediumReview
	}
	return input, nil
}

// ReviewMedium cannot whitelist unsupported media or turn a topic-only edit
// into a semantic filter. It is a stateless interpretation artifact only.
func (s Service) ReviewMedium(_ context.Context, userID uuid.UUID, input MediumReviewRequest) (MediumReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validMediumReview(input) {
		return MediumReviewResult{}, ErrInvalidMediumReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return MediumReviewResult{}, ErrStaleDateReview
	}
	status := "blocked_unsupported"
	if input.Decision == "topic_only" {
		status = "user_says_topic_only"
	}
	return MediumReviewResult{ReviewVersion: MediumReviewVersion, ReferenceDate: input.ReferenceDate,
		Origin: "user_edit", Phrase: input.Phrase, Decision: input.Decision, Status: status,
		CriterionCoverage: "unverified", SearchReady: false}, nil
}
