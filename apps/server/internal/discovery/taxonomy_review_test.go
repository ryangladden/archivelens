package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTaxonomyReviewValidatesDeployedLabelsButNeverDocumentEvidence(t *testing.T) {
	parser := &parserStub{result: sample()}
	people := &personStub{}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	for _, tc := range []struct {
		kind, label, version string
	}{
		{"emotion", "angry", "emotions-v2"},
		{"theme", "political_civic_life", "themes-v3"},
		{"theme", "decisions_and_tradeoffs", "themes-v3"},
	} {
		input := TaxonomyReviewRequest{Query: "letters", ReferenceDate: "2026-11-06", Kind: tc.kind,
			RequestedTerm: "my choice", Label: tc.label, Match: "adjacent", ConfirmUserEdit: true}
		result, err := service.ReviewTaxonomy(context.Background(), uuid.New(), input)
		if err != nil || result.Label != tc.label || result.TaxonomyVersion != tc.version ||
			result.Origin != "user_edit" || result.SearchReady || result.CriterionCoverage != "unverified" ||
			parser.called != 0 || len(people.names) != 0 || len(people.selected) != 0 {
			t.Fatal("taxonomy edit became model, Person or document evidence", err)
		}
		input.Kind = "emotion"
		input.Label = "political_civic_life"
		if _, err := service.ReviewTaxonomy(context.Background(), uuid.New(), input); !errors.Is(err, ErrInvalidTaxonomyReview) {
			t.Fatal("theme label accepted as emotion")
		}
	}
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.ReviewTaxonomy(context.Background(), uuid.New(), TaxonomyReviewRequest{
		Query: "letters", ReferenceDate: "2026-11-06", Kind: "emotion", RequestedTerm: "angry",
		Label: "angry", Match: "exact", ConfirmUserEdit: true,
	}); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("user label selection survived UTC reference expiry")
	}
}

func TestTaxonomyReviewRejectsModelScoresUnknownFieldsAndDuplicateKeys(t *testing.T) {
	valid := `{"query":"letters","reference_date":"2026-11-06","kind":"emotion","requested_term":"angry","label":"angry","match":"exact","confirm_user_edit":true}`
	if _, err := ParseTaxonomyReviewRequest([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`, `[]`, strings.Replace(valid, `"kind":"emotion"`, `"kind":"medium"`, 1),
		strings.Replace(valid, `"match":"exact"`, `"match":"probable"`, 1),
		strings.Replace(valid, `"requested_term":"angry"`, `"requested_term":null`, 1),
		strings.Replace(valid, `"label":"angry"`, `"label":"private\nlabel"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"confidence":0.99`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(valid, `"label":"angry"`, `"label":"angry","label":"not_deployed"`, 1),
		strings.Replace(valid, `"query":"letters"`, `"query":"letters","Query":"private"`, 1),
		strings.Replace(valid, `"reference_date":"2026-11-06"`, `"reference_date":"not-a-date"`, 1),
		valid + strings.Repeat("x", 2048),
	} {
		if _, err := ParseTaxonomyReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidTaxonomyReview) {
			t.Fatal("unsafe taxonomy review reached provider/candidate resolution")
		}
	}
}
