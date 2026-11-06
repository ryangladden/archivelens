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

const RelationshipReviewVersion = "discovery-relationship-review-v1"

var ErrInvalidRelationshipReview = errors.New("invalid Discovery relationship review")

type RelationshipReviewRequest struct {
	Query           string `json:"query"`
	ReferenceDate   string `json:"reference_date"`
	Role            string `json:"role"`      // author or mentioned
	Direction       string `json:"direction"` // to_user or to_author
	Term            string `json:"term"`
	ConfirmUserEdit bool   `json:"confirm_user_edit"`
}

type RelationshipReviewResult struct {
	ReviewVersion            string           `json:"review_version"`
	RelationshipVersion      string           `json:"relationship_version"`
	RelationshipClassVersion string           `json:"relationship_class_version"`
	ReferenceDate            string           `json:"reference_date"`
	Origin                   string           `json:"origin"`
	Role                     string           `json:"role"`
	Direction                string           `json:"direction"`
	RequestedRelationship    RelationshipTerm `json:"requested_relationship"`
	CriterionCoverage        string           `json:"criterion_coverage"`
	SearchReady              bool             `json:"search_ready"`
}

func validRelationshipReview(input RelationshipReviewRequest) bool {
	if !validText(input.Query, 200) || input.Query == "" ||
		!validText(input.Term, 80) || input.Term == "" ||
		(input.Role != "author" && input.Role != "mentioned") ||
		(input.Direction != "to_user" && input.Direction != "to_author") ||
		(input.Role == "author" && input.Direction == "to_author") || !input.ConfirmUserEdit {
		return false
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	return err == nil && day.Year() >= 3 && day.Format("2006-01-02") == input.ReferenceDate
}

// Clients cannot supply normalized values, class options, relationship edges,
// model provenance or Person IDs. The reviewer must explicitly choose the
// direction and term; Go owns the supported vocabulary and expansion.
func ParseRelationshipReviewRequest(data []byte) (RelationshipReviewRequest, error) {
	if len(data) == 0 || len(data) > 2048 || !utf8.Valid(data) {
		return RelationshipReviewRequest{}, ErrInvalidRelationshipReview
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || len(keys) != 6 {
		return RelationshipReviewRequest{}, ErrInvalidRelationshipReview
	}
	for _, key := range []string{"query", "reference_date", "role", "direction", "term", "confirm_user_edit"} {
		if !keys[key] {
			return RelationshipReviewRequest{}, ErrInvalidRelationshipReview
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var fields struct {
		Query           *string `json:"query"`
		ReferenceDate   *string `json:"reference_date"`
		Role            *string `json:"role"`
		Direction       *string `json:"direction"`
		Term            *string `json:"term"`
		ConfirmUserEdit *bool   `json:"confirm_user_edit"`
	}
	if decoder.Decode(&fields) != nil || decoder.Decode(new(any)) != io.EOF ||
		fields.Query == nil || fields.ReferenceDate == nil || fields.Role == nil ||
		fields.Direction == nil || fields.Term == nil || fields.ConfirmUserEdit == nil {
		return RelationshipReviewRequest{}, ErrInvalidRelationshipReview
	}
	input := RelationshipReviewRequest{Query: *fields.Query, ReferenceDate: *fields.ReferenceDate,
		Role: *fields.Role, Direction: *fields.Direction, Term: *fields.Term,
		ConfirmUserEdit: *fields.ConfirmUserEdit}
	if !validRelationshipReview(input) {
		return RelationshipReviewRequest{}, ErrInvalidRelationshipReview
	}
	return input, nil
}

// ReviewRelationship proposes a user-owned intent only, not a verified edge
// or permission to retrieve documents. Unsupported or conflicting terms must
// be corrected by the user, never silently translated into an edge.
func (s Service) ReviewRelationship(_ context.Context, userID uuid.UUID, input RelationshipReviewRequest) (RelationshipReviewResult, error) {
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil || !validRelationshipReview(input) {
		return RelationshipReviewResult{}, ErrInvalidRelationshipReview
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
		return RelationshipReviewResult{}, ErrStaleDateReview
	}
	term := NormalizeRelationship(input.Term, input.Direction)
	if term.Status != "exact" && term.Status != "class" {
		return RelationshipReviewResult{}, ErrInvalidRelationshipReview
	}
	return RelationshipReviewResult{ReviewVersion: RelationshipReviewVersion,
		RelationshipVersion: RelationshipNormalizationVersion, RelationshipClassVersion: RelationshipClassVersion,
		ReferenceDate: input.ReferenceDate, Origin: "user_edit", Role: input.Role, Direction: input.Direction,
		RequestedRelationship: term, CriterionCoverage: "unverified", SearchReady: false}, nil
}
