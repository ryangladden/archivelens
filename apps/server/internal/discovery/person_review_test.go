package discovery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPersonReviewSelectsThirdPermittedIDAndRechecksRevocation(t *testing.T) {
	user, first, second, third, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	parser := &parserStub{result: sample()}
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {first, second, third}}}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC) }}
	// The name is an explicit user edit; it need not be in the original query.
	body := fmt.Sprintf(`{"query":"letters","reference_date":"2026-11-06","role":"author","name":"Ada","person_id":%q,"confirm_user_edit":true}`, third)
	input, err := ParsePersonReviewRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.ReviewPerson(context.Background(), user, input)
	if err != nil || result.PersonID != third || result.Role != "author" || result.Origin != "user_edit" ||
		result.SearchReady || result.CriterionCoverage != "unverified" || parser.called != 0 ||
		len(people.names) != 0 || len(people.selected) != 1 || people.user != user {
		t.Fatal("explicit, accessible third identity was lost or treated as model/search evidence", err)
	}
	input.PersonID = hidden
	if _, err := service.ReviewPerson(context.Background(), user, input); !errors.Is(err, ErrInvalidPersonReview) {
		t.Fatal("inaccessible Person ID was accepted")
	}
	input.PersonID = third
	people.people["Ada"] = []uuid.UUID{first, second} // permission revoked on the next request
	if _, err := service.ReviewPerson(context.Background(), user, input); !errors.Is(err, ErrInvalidPersonReview) {
		t.Fatal("previous selection survived permission revocation")
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	before := len(people.selected)
	if _, err := service.ReviewPerson(context.Background(), user, input); !errors.Is(err, ErrStaleDateReview) ||
		len(people.selected) != before {
		t.Fatal("stale selection queried People or changed the reference date")
	}
}

func TestPersonReviewRejectsMalformedAndInjectedUserInputs(t *testing.T) {
	id := uuid.New().String()
	body := fmt.Sprintf(`{"query":"letters","reference_date":"2026-11-06","role":"mentioned","name":"Ada","person_id":%q,"confirm_user_edit":true}`, id)
	for _, invalid := range []string{
		`{}`, `[]`, strings.Replace(body, `"role":"mentioned"`, `"role":"subject"`, 1),
		strings.Replace(body, `"name":"Ada"`, `"name":null`, 1),
		strings.Replace(body, `"name":"Ada"`, `"name":"Adaline"`, 1) + `{}`,
		strings.Replace(body, `"person_id":`+fmt.Sprintf("%q", id), `"person_id":null`, 1),
		strings.Replace(body, id, strings.ToUpper(id), 1),
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(body, `"confirm_user_edit":true`, `"confirm_user_edit":true,"relationship_to_user":["wife"]`, 1),
		strings.Replace(body, `"role":"mentioned"`, `"role":"mentioned","role":"author"`, 1),
		strings.Replace(body, `"query":"letters"`, `"query":"letters","Query":"private"`, 1),
		strings.Replace(body, `"name":"Ada"`, `"name":"Ada\nSmith"`, 1),
		strings.Replace(body, `"reference_date":"2026-11-06"`, `"reference_date":"2026-11-6"`, 1),
		body + strings.Repeat("x", 2048),
	} {
		if _, err := ParsePersonReviewRequest([]byte(invalid)); !errors.Is(err, ErrInvalidPersonReview) {
			t.Fatal("untrusted Person review input accepted")
		}
	}
}

type failingPersonSelection struct{ personStub }

func (failingPersonSelection) CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error) {
	return false, errors.New("private dependency error")
}

func TestPersonReviewPreservesInfrastructureFailureWithoutAcceptingIdentity(t *testing.T) {
	service := Service{Parser: &parserStub{}, Persons: &failingPersonSelection{},
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	_, err := service.ReviewPerson(context.Background(), uuid.New(), PersonReviewRequest{
		Query: "letters", ReferenceDate: "2026-11-06", Role: "mentioned", Name: "Ada",
		PersonID: uuid.New(), ConfirmUserEdit: true,
	})
	if err == nil || errors.Is(err, ErrInvalidPersonReview) {
		t.Fatal("database failure was mislabeled as an unknown Person")
	}
}
