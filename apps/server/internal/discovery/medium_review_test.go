package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMediumReviewKeepsUnsupportedRequestsBlockedAndTopicsUnapplied(t *testing.T) {
	parser := &parserStub{result: sample()}
	people := &personStub{}
	service := Service{Parser: parser, Persons: people,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC) }}
	input := MediumReviewRequest{Query: "an audio interview with Ada", ReferenceDate: "2026-11-06",
		Phrase: "audio interview", Decision: "unsupported_medium", ConfirmUserEdit: true}
	blocked, err := service.ReviewMedium(context.Background(), uuid.New(), input)
	if err != nil || blocked.Status != "blocked_unsupported" || blocked.SearchReady ||
		blocked.CriterionCoverage != "unverified" || blocked.Origin != "user_edit" ||
		parser.called != 0 || len(people.names) != 0 || len(people.selected) != 0 {
		t.Fatal("unsupported medium became an authorized or resolved archive search", err)
	}
	input.Query = "letters about audio interviews"
	input.Phrase = "audio interviews"
	input.Decision = "topic_only"
	topic, err := service.ReviewMedium(context.Background(), uuid.New(), input)
	if err != nil || topic.Status != "user_says_topic_only" || topic.SearchReady ||
		topic.CriterionCoverage != "unverified" || parser.called != 0 {
		t.Fatal("topic correction became a semantic query or search authorization", err)
	}
	input.Query = "letters about audiobooks"
	if _, err := service.ReviewMedium(context.Background(), uuid.New(), input); !errors.Is(err, ErrInvalidMediumReview) {
		t.Fatal("phrase inside a longer word was accepted as literal query intent")
	}
	input.Query = "letters about audio interviews"
	service.Now = func() time.Time { return time.Date(2026, time.November, 7, 0, 0, 0, 0, time.UTC) }
	if _, err := service.ReviewMedium(context.Background(), uuid.New(), input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("medium review silently used a new reference day")
	}
}

func TestMediumReviewRejectsUnknownFieldsNullAndUnsupportedDecisions(t *testing.T) {
	valid := `{"query":"letters about audio","reference_date":"2026-11-06","phrase":"audio","decision":"topic_only","confirm_user_edit":true}`
	if _, err := ParseMediumReviewRequest([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`, `[]`, strings.Replace(valid, `"phrase":"audio"`, `"phrase":null`, 1),
		strings.Replace(valid, `"phrase":"audio"`, `"phrase":"video"`, 1),
		strings.Replace(valid, `"decision":"topic_only"`, `"decision":"supported_medium"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":false`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"document_type":"letter"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"person_id":"private"`, 1),
		strings.Replace(valid, `"confirm_user_edit":true`, `"confirm_user_edit":true,"semantic_query":"audio"`, 1),
		strings.Replace(valid, `"decision":"topic_only"`, `"decision":"topic_only","Decision":"supported_medium"`, 1),
		strings.Replace(valid, `"query":"letters about audio"`, `"query":"letters about audio\n"`, 1),
		strings.Replace(valid, `"reference_date":"2026-11-06"`, `"reference_date":"2026-11-6"`, 1),
		valid + strings.Repeat("x", 2048),
	} {
		if _, err := ParseMediumReviewRequest([]byte(body)); !errors.Is(err, ErrInvalidMediumReview) {
			t.Fatal("untrusted medium correction accepted")
		}
	}
}
