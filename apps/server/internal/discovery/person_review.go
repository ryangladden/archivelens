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

const PersonReviewVersion = "discovery-person-review-v1"

var ErrInvalidPersonReview = errors.New("invalid or inaccessible Discovery Person review")

type PersonSelector interface {
	CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error)
}

// A user supplies the name/ID/role explicitly. These fields are not model
// provenance and cannot create a relationship edge or document evidence.
type PersonReviewRequest struct {
	Query           string    `json:"query"`
	ReferenceDate   string    `json:"reference_date"`
	Role            string    `json:"role"` // author or mentioned
	Name            string    `json:"name"`
	PersonID        uuid.UUID `json:"person_id"`
	ConfirmUserEdit bool      `json:"confirm_user_edit"`
}

type PersonReviewResult struct {
	ReviewVersion     string    `json:"review_version"`
	ReferenceDate     string    `json:"reference_date"`
	Origin            string    `json:"origin"`
	Role              string    `json:"role"`
	Name              string    `json:"name"`
	PersonID          uuid.UUID `json:"person_id"` // only after current permission recheck
	CriterionCoverage string    `json:"criterion_coverage"`
	SearchReady       bool      `json:"search_ready"`
}

func validPersonReview(input PersonReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.Name, 160) || input.Name == "" ||
		(input.Role != "author" && input.Role != "mentioned") ||
		input.PersonID == uuid.Nil || !input.ConfirmUserEdit {
		return false
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	return err == nil && day.Year() >= 3 && day.Format("2006-01-02") == input.ReferenceDate
}

// ParsePersonReviewRequest rejects model provenance, extraneous relationships,
// duplicate keys, nulls, and noncanonical UUIDs. A caller-supplied ID alone
// never proves selection or permission; an explicit
// user selection is still permission checked on *every* request.
func ParsePersonReviewRequest(data []byte) (PersonReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return PersonReviewRequest{}, ErrInvalidPersonReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 6 {
		return PersonReviewRequest{}, ErrInvalidPersonReview
	}
	for _, key := range []string{"query", "reference_date", "role", "name", "person_id", "confirm_user_edit"} {
		if !keys[key] {
			return PersonReviewRequest{}, ErrInvalidPersonReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string `json:"query"`
		ReferenceDate   *string `json:"reference_date"`
		Role            *string `json:"role"`
		Name            *string `json:"name"`
		PersonID        *string `json:"person_id"`
		ConfirmUserEdit *bool   `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.Role == nil ||
		fields.Name == nil || fields.PersonID == nil || fields.ConfirmUserEdit == nil {
		return PersonReviewRequest{}, ErrInvalidPersonReview
	}
	id, err := uuid.Parse(*fields.PersonID)
	if err != nil || id == uuid.Nil || id.String() != *fields.PersonID {
		return PersonReviewRequest{}, ErrInvalidPersonReview
	}
	input := PersonReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		Role: *fields.Role, Name: *fields.Name, PersonID: id, ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validPersonReview(input) {
		return PersonReviewRequest{}, ErrInvalidPersonReview
	}
	return input, nil
}

// ReviewPerson never relies on a prior preview as an access grant. The name
// and selected ID must be *currently* visible together to this user. A missing
// selector fails closed, not by falling back to a truncated candidate list.
func (s Service) ReviewPerson(ctx context.Context, userID uuid.UUID, input PersonReviewRequest) (PersonReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validPersonReview(input) {
		return PersonReviewResult{}, ErrInvalidPersonReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return PersonReviewResult{}, ErrStaleDateReview
	}
	selector, ok := s.Persons.(PersonSelector)
	if !ok {
		return PersonReviewResult{}, ErrInvalidPersonReview
	}
	permitted, err := selector.CanSelect(ctx, userID, input.Name, input.PersonID)
	if err != nil {
		return PersonReviewResult{}, err // infrastructure failure, never disguise as unknown Person
	}
	if !permitted {
		return PersonReviewResult{}, ErrInvalidPersonReview // no existence/permission oracle
	}
	return PersonReviewResult{ReviewVersion: PersonReviewVersion, ReferenceDate: input.ReferenceDate,
		Origin: "user_edit", Role: input.Role, Name: input.Name, PersonID: input.PersonID,
		CriterionCoverage: "unverified", SearchReady: false}, nil
}
