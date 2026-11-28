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
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

const TaxonomyReviewVersion = "discovery-taxonomy-review-v1"

var ErrInvalidTaxonomyReview = errors.New("invalid Discovery taxonomy review")

type TaxonomyReviewRequest struct {
	Query           string `json:"query"`
	ReferenceDate   string `json:"reference_date"`
	Kind            string `json:"kind"` // emotion or theme
	RequestedTerm   string `json:"requested_term"`
	Label           string `json:"label"`
	Match           string `json:"match"` // exact or adjacent; not document evidence
	ConfirmUserEdit bool   `json:"confirm_user_edit"`
}

type TaxonomyReviewResult struct {
	ReviewVersion     string `json:"review_version"`
	ReferenceDate     string `json:"reference_date"`
	Origin            string `json:"origin"`
	Kind              string `json:"kind"`
	TaxonomyVersion   string `json:"taxonomy_version"`
	RequestedTerm     string `json:"requested_term"`
	Label             string `json:"label"`
	Match             string `json:"match"`
	CriterionCoverage string `json:"criterion_coverage"`
	SearchReady       bool   `json:"search_ready"`
}

func validTaxonomyReview(input TaxonomyReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.RequestedTerm, 80) || input.RequestedTerm == "" ||
		!validText(input.Label, 80) || input.Label == "" ||
		(input.Kind != "emotion" && input.Kind != "theme") ||
		(input.Match != "exact" && input.Match != "adjacent") || !input.ConfirmUserEdit {
		return false
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	return err == nil && day.Year() >= 3 && day.Format("2006-01-02") == input.ReferenceDate
}

// User edits may select only deployed labels; arbitrary raw model scores,
// label reasons, document evidence, IDs and nested criteria are not accepted.
func ParseTaxonomyReviewRequest(data []byte) (TaxonomyReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return TaxonomyReviewRequest{}, ErrInvalidTaxonomyReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 7 {
		return TaxonomyReviewRequest{}, ErrInvalidTaxonomyReview
	}
	for _, key := range []string{"query", "reference_date", "kind", "requested_term", "label", "match", "confirm_user_edit"} {
		if !keys[key] {
			return TaxonomyReviewRequest{}, ErrInvalidTaxonomyReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string `json:"query"`
		ReferenceDate   *string `json:"reference_date"`
		Kind            *string `json:"kind"`
		RequestedTerm   *string `json:"requested_term"`
		Label           *string `json:"label"`
		Match           *string `json:"match"`
		ConfirmUserEdit *bool   `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.Kind == nil ||
		fields.RequestedTerm == nil || fields.Label == nil || fields.Match == nil || fields.ConfirmUserEdit == nil {
		return TaxonomyReviewRequest{}, ErrInvalidTaxonomyReview
	}
	input := TaxonomyReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		Kind: *fields.Kind, RequestedTerm: *fields.RequestedTerm, Label: *fields.Label,
		Match: *fields.Match, ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validTaxonomyReview(input) {
		return TaxonomyReviewRequest{}, ErrInvalidTaxonomyReview
	}
	return input, nil
}

// ReviewTaxonomy validates a user-owned label against current deployed catalogs
// without a provider, Person lookup, search filter, or confirmed document match.
func (s Service) ReviewTaxonomy(_ context.Context, userID uuid.UUID, input TaxonomyReviewRequest) (TaxonomyReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validTaxonomyReview(input) {
		return TaxonomyReviewResult{}, ErrInvalidTaxonomyReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return TaxonomyReviewResult{}, ErrStaleDateReview
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return TaxonomyReviewResult{}, err
	}
	allowed, version := emotions, "emotions-v2"
	if input.Kind == "theme" {
		allowed, version = themes, jobs.CurrentThemeTaxonomyVersion
	}
	if !allowed[input.Label] {
		return TaxonomyReviewResult{}, ErrInvalidTaxonomyReview
	}
	return TaxonomyReviewResult{ReviewVersion: TaxonomyReviewVersion, ReferenceDate: input.ReferenceDate,
		Origin: "user_edit", Kind: input.Kind, TaxonomyVersion: version,
		RequestedTerm: input.RequestedTerm, Label: input.Label, Match: input.Match,
		CriterionCoverage: "unverified", SearchReady: false}, nil
}
