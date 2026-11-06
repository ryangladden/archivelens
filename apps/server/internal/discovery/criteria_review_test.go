package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCriteriaReviewAcceptsOnlyBoundedExplicitUserEdits(t *testing.T) {
	input, err := ParseCriteriaReviewRequest([]byte(`{"query":"letters about politics","reference_date":"2026-11-06","document_types":["letter"],"semantic_query":"politics","confirm_user_edit":true}`))
	if err != nil {
		t.Fatal(err)
	}
	parser := &parserStub{result: sample()}
	people := &personStub{}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 23, 59, 0, 0, time.UTC) }}
	result, err := service.ReviewCriteria(context.Background(), uuid.New(), input)
	if err != nil || result.ReviewVersion != CriteriaReviewVersion || result.Origin != "user_edit" ||
		result.CriterionCoverage != "unverified" || result.SearchReady ||
		len(result.DocumentTypes) != 1 || result.DocumentTypes[0] != "letter" || result.SemanticQuery != "politics" ||
		parser.called != 0 || len(people.names) != 0 {
		t.Fatal("review leaked a model/Person lookup or claimed search readiness", err)
	}
	input.DocumentTypes[0] = "journal"
	if result.DocumentTypes[0] != "letter" {
		t.Fatal("review result aliased mutable client input")
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.ReviewCriteria(context.Background(), uuid.New(), input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("review silently changed its captured UTC day")
	}
}

func TestCriteriaReviewRejectsUnknownIDsProvenanceAndAmbiguousInput(t *testing.T) {
	valid := `{"query":"letters","reference_date":"2026-11-06","document_types":["letter"],"semantic_query":"","confirm_user_edit":true}`
	for _, body := range []string{
		`{}`, `[]`, strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(valid, `"document_types":["letter"]`, `"document_types":null`, 1),
		strings.Replace(valid, `"document_types":["letter"]`, `"document_types":["audio"]`, 1),
		strings.Replace(valid, `"document_types":["letter"]`, `"document_types":["letter","letter"]`, 1),
		strings.Replace(valid, `"document_types":["letter"]`, `"document_types":[]`, 1),
		strings.Replace(valid, `"semantic_query":""`, `"semantic_query":null`, 1),
		strings.Replace(valid, `"semantic_query":""`, `"semantic_query":"private\ntext"`, 1),
		strings.Replace(valid, `"query":"letters"`, `"query":"letters","query":"other"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"model":"fake"`, 1),
		strings.Replace(valid, `"reference_date":"2026-11-06"`, `"reference_date":"2026-11-6"`, 1),
		valid + `{}`, valid + strings.Repeat("x", 2048),
	} {
		if _, err := ParseCriteriaReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidCriteriaReview) {
			t.Fatal("unsafe client edit was accepted")
		}
	}
	service := Service{Parser: &parserStub{}, Persons: &personStub{},
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	if _, err := service.ReviewCriteria(context.Background(), uuid.New(), CriteriaReviewRequest{
		Query: "letters", ReferenceDate: "2026-11-06", DocumentTypes: []string{"audio"}, ConfirmUserEdit: true,
	}); !errors.Is(err, ErrInvalidCriteriaReview) {
		t.Fatal("internal caller bypassed correction validation")
	}
}
