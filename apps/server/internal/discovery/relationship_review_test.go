package discovery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRelationshipReviewNormalizesOnlyExplicitSupportedIntent(t *testing.T) {
	parser := &parserStub{result: sample()}
	people := &personStub{}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	input := RelationshipReviewRequest{Query: "letters", ReferenceDate: "2026-11-06", Role: "author",
		Direction: "to_user", Term: "my sister", ConfirmUserEdit: true}
	result, err := service.ReviewRelationship(context.Background(), uuid.New(), input)
	if err != nil || result.RequestedRelationship.Status != "exact" ||
		result.RequestedRelationship.Value != "sister" || result.Direction != "to_user" ||
		result.RelationshipVersion != RelationshipNormalizationVersion ||
		result.RelationshipClassVersion != RelationshipClassVersion || result.Origin != "user_edit" ||
		result.CriterionCoverage != "unverified" || result.SearchReady ||
		parser.called != 0 || len(people.names) != 0 || len(people.selected) != 0 {
		t.Fatal("user relationship intent became model output, identity or evidence", err)
	}
	input.Role, input.Direction, input.Term = "mentioned", "to_author", "author's relative"
	result, err = service.ReviewRelationship(context.Background(), uuid.New(), input)
	if err != nil || result.RequestedRelationship.Status != "class" ||
		result.RequestedRelationship.Value != "family" ||
		!slices.Contains(result.RequestedRelationship.Options, "sister") ||
		slices.Contains(result.RequestedRelationship.Options, "former_spouse") {
		t.Fatal("broad class lost versioned family semantics", err)
	}
	for _, tc := range []struct{ role, direction, term string }{
		{"author", "to_author", "wife"},
		{"mentioned", "to_user", "author's wife"},
		{"mentioned", "to_author", "my wife"},
		{"author", "to_user", "brother or sister"},
		{"author", "to_user", "grandpa"},
		{"author", "to_user", "former_spouse or wife"},
	} {
		input.Role, input.Direction, input.Term = tc.role, tc.direction, tc.term
		if _, err := service.ReviewRelationship(context.Background(), uuid.New(), input); !errors.Is(err, ErrInvalidRelationshipReview) {
			t.Fatal("ambiguous, unrecognized or contradictory relationship was accepted")
		}
	}
	input.Role, input.Direction, input.Term = "author", "to_user", "sister"
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.ReviewRelationship(context.Background(), uuid.New(), input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("relationship correction silently changed UTC reference")
	}
}

func TestRelationshipReviewRejectsInjectedFieldsAndInvalidJSON(t *testing.T) {
	valid := `{"query":"letters","reference_date":"2026-11-06","role":"author","direction":"to_user","term":"wife","confirm_user_edit":true}`
	if _, err := ParseRelationshipReviewRequest([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`, `[]`, strings.Replace(valid, `"role":"author"`, `"role":"subject"`, 1),
		strings.Replace(valid, `"direction":"to_user"`, `"direction":"to_person"`, 1),
		strings.Replace(valid, `"term":"wife"`, `"term":null`, 1),
		strings.Replace(valid, `"term":"wife"`, `"term":"my\nwife"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"options":["wife"]`, 1),
		strings.Replace(valid, `"direction":"to_user"`, `"direction":"to_user","direction":"to_author"`, 1),
		strings.Replace(valid, `"query":"letters"`, `"query":"letters","Query":"private"`, 1),
		strings.Replace(valid, `"reference_date":"2026-11-06"`, `"reference_date":"2026-11-6"`, 1),
		valid + strings.Repeat("x", 2048),
	} {
		if _, err := ParseRelationshipReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidRelationshipReview) {
			t.Fatal("untrusted relationship review input accepted")
		}
	}
}
