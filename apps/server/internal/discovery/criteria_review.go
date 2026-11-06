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

const CriteriaReviewVersion = "discovery-criteria-review-v1"

var ErrInvalidCriteriaReview = errors.New("invalid Discovery criteria review")

// CriteriaReviewRequest is an explicit, narrow *user edit*, not a worker
// interpretation. Names, relationship edges, model fields, date bounds and
// provider provenance cannot be supplied through this contract.
type CriteriaReviewRequest struct {
	Query           string   `json:"query"`
	ReferenceDate   string   `json:"reference_date"`
	DocumentTypes   []string `json:"document_types"`
	SemanticQuery   string   `json:"semantic_query"`
	ConfirmUserEdit bool     `json:"confirm_user_edit"`
}

type CriteriaReviewResult struct {
	ReviewVersion     string   `json:"review_version"`
	ReferenceDate     string   `json:"reference_date"`
	Origin            string   `json:"origin"` // user_edit, never model_verified
	DocumentTypes     []string `json:"document_types"`
	SemanticQuery     string   `json:"semantic_query"`
	CriterionCoverage string   `json:"criterion_coverage"`
	SearchReady       bool     `json:"search_ready"`
}

func validCriteriaReview(input CriteriaReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.SemanticQuery, 200) || !input.ConfirmUserEdit ||
		input.DocumentTypes == nil || len(input.DocumentTypes) > 2 ||
		(len(input.DocumentTypes) == 0 && input.SemanticQuery == "") {
		return false
	}
	seen := map[string]bool{}
	for _, kind := range input.DocumentTypes {
		if kind != "letter" && kind != "journal" || seen[kind] {
			return false
		}
		seen[kind] = true
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	return err == nil && day.Year() >= 3 && day.Format("2006-01-02") == input.ReferenceDate
}

// ParseCriteriaReviewRequest rejects duplicate/unknown fields and JSON null
// in required fields before the request can reach a service or any provider.
func ParseCriteriaReviewRequest(data []byte) (CriteriaReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return CriteriaReviewRequest{}, ErrInvalidCriteriaReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 5 {
		return CriteriaReviewRequest{}, ErrInvalidCriteriaReview
	}
	for _, key := range []string{"query", "reference_date", "document_types", "semantic_query", "confirm_user_edit"} {
		if !keys[key] {
			return CriteriaReviewRequest{}, ErrInvalidCriteriaReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string   `json:"query"`
		ReferenceDate   *string   `json:"reference_date"`
		DocumentTypes   *[]string `json:"document_types"`
		SemanticQuery   *string   `json:"semantic_query"`
		ConfirmUserEdit *bool     `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.DocumentTypes == nil ||
		fields.SemanticQuery == nil || fields.ConfirmUserEdit == nil {
		return CriteriaReviewRequest{}, ErrInvalidCriteriaReview
	}
	input := CriteriaReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		DocumentTypes: *fields.DocumentTypes, SemanticQuery: *fields.SemanticQuery,
		ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validCriteriaReview(input) {
		return CriteriaReviewRequest{}, ErrInvalidCriteriaReview
	}
	return input, nil
}

// ReviewCriteria preserves only bounded user edits and never reuses a model
// proposal or confirms that every requested criterion has been understood.
// A new preview is required after UTC midnight; decisions are not persisted.
func (s Service) ReviewCriteria(_ context.Context, userID uuid.UUID, input CriteriaReviewRequest) (CriteriaReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validCriteriaReview(input) {
		return CriteriaReviewResult{}, ErrInvalidCriteriaReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return CriteriaReviewResult{}, ErrStaleDateReview
	}
	return CriteriaReviewResult{ReviewVersion: CriteriaReviewVersion, ReferenceDate: input.ReferenceDate,
		Origin: "user_edit", DocumentTypes: append([]string{}, input.DocumentTypes...),
		SemanticQuery: input.SemanticQuery, CriterionCoverage: "unverified", SearchReady: false}, nil
}
