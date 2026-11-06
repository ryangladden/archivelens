package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func evaluationReferenceDate(caseDate, fallback string) (time.Time, error) {
	if caseDate == "" {
		caseDate = fallback // legacy synthetic exports; independent exports supply each date
	}
	frozen, err := time.Parse("2006-01-02", caseDate)
	if err != nil || frozen.Year() < 3 || frozen.Format("2006-01-02") != caseDate {
		return time.Time{}, fmt.Errorf("evaluation reference date absent or invalid")
	}
	return frozen, nil
}

func TestPhase1EvaluationUsesPerCaseFrozenUTCDate(t *testing.T) {
	frozen, err := evaluationReferenceDate("2026-12-01", "2026-11-06")
	if err != nil || frozen.Format("2006-01-02") != "2026-12-01" {
		t.Fatal("per-case reference was replaced with a global clock")
	}
	fallback, err := evaluationReferenceDate("", "2026-11-06")
	if err != nil || fallback.Format("2006-01-02") != "2026-11-06" {
		t.Fatal("legacy synthetic date unavailable")
	}
	if _, err := evaluationReferenceDate("2026-11-6", "2026-11-06"); err == nil {
		t.Fatal("invalid per-case date silently fell back to global reference")
	}
	if _, err := evaluationReferenceDate("", ""); err == nil {
		t.Fatal("unfrozen independent evaluation accepted")
	}
}

// This opt-in test validates real worker observations through the same Go
// Service as the disabled preview, without a database or public route. Never
// print the synthetic query, model response, or provider errors in failures.
func TestPhase1AnnotatedWorkerObservations(t *testing.T) {
	path := os.Getenv("DISCOVERY_PHASE1_EVAL_FILE")
	if path == "" {
		t.Skip("set DISCOVERY_PHASE1_EVAL_FILE to a synthetic probe export")
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 2*1024*1024 {
		t.Fatal("evaluation file unavailable or oversized")
	}
	type expectations struct {
		RequiredClarifications  []string        `json:"required_clarifications"`
		ForbiddenClarifications []string        `json:"forbidden_clarifications"`
		AuthorStatus            *string         `json:"author_status"`
		MentionStatus           *string         `json:"mention_status"`
		AuthorToUser            *[]string       `json:"author_to_user"`
		MentionToUser           *[]string       `json:"mention_to_user"`
		MentionToAuthor         *[]string       `json:"mention_to_author"`
		DocumentTypes           *[]string       `json:"document_types"`
		EmotionLabels           *[]string       `json:"emotion_labels"`
		ResolvedPeriods         *[]string       `json:"resolved_periods"`
		Date                    json.RawMessage `json:"date"`
	}
	var export struct {
		CaseCount     int    `json:"case_count"`
		ReferenceDate string `json:"reference_date"`
		Observations  []struct {
			Query            string          `json:"query"`
			ReferenceDate    string          `json:"reference_date"`
			Worker           json.RawMessage `json:"worker"`
			WorkerMismatches []string        `json:"worker_mismatches"`
			GoExpected       expectations    `json:"go_expected"`
		} `json:"observations"`
	}
	if err := json.Unmarshal(data, &export); err != nil || export.CaseCount < 8 ||
		len(export.Observations) != export.CaseCount {
		t.Fatal("invalid evaluation export or incomplete fixture")
	}
	personID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	for index, item := range export.Observations {
		t.Run(fmt.Sprintf("case_%02d", index+1), func(t *testing.T) {
			// Independent cases may have different frozen UTC dates. Do not
			// re-derive any of them using the evaluator machine's clock.
			frozen, err := evaluationReferenceDate(item.ReferenceDate, export.ReferenceDate)
			if err != nil {
				t.Fatal(err)
			}
			caseDate := frozen.Format("2006-01-02")
			for _, field := range item.WorkerMismatches {
				t.Errorf("worker %s mismatched annotation", field)
			}
			if len(item.Worker) == 0 {
				t.Fatal("provider did not return an interpretation")
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/discovery/interpret" || r.Method != http.MethodPost ||
					r.Header.Get("Authorization") != "Bearer evaluation-token" {
					t.Error("evaluation worker request missing authentication or wrong route")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(item.Worker)
			}))
			defer server.Close()
			people := &personStub{people: map[string][]uuid.UUID{"Ada": {personID}}}
			result, err := (Service{Parser: NewWorkerParser(server.URL, "evaluation-token"), Persons: people,
				Now: func() time.Time { return frozen }}).
				Interpret(context.Background(), uuid.New(), item.Query)
			if err != nil {
				t.Fatal("Go rejected worker output; inspect with a local synthetic-only debugger")
			}
			check := func(field string, good bool) {
				if !good {
					t.Errorf("Go-validated %s mismatched annotation", field)
				}
			}
			check("frozen UTC reference", result.ReferenceDate == caseDate)
			check("preview coverage", result.CriterionCoverage == "unverified" && !result.SearchReady &&
				result.ReviewContractVersion == ReviewContractVersion && len(result.ReviewChecklist) == 8)
			codes := map[string]bool{}
			for _, warning := range result.Clarifications {
				codes[warning.Code] = true
			}
			for _, code := range item.GoExpected.RequiredClarifications {
				check("required clarification "+code, codes[code])
			}
			for _, code := range item.GoExpected.ForbiddenClarifications {
				check("forbidden clarification "+code, !codes[code])
			}
			authorStatus := "absent"
			if result.AuthorMatch != nil {
				authorStatus = result.AuthorMatch.Status
			}
			if item.GoExpected.AuthorStatus != nil {
				check("author status", authorStatus == *item.GoExpected.AuthorStatus)
			}
			if item.GoExpected.MentionStatus != nil {
				check("mention status", len(result.MentionMatches) == 1 &&
					result.MentionMatches[0].Status == *item.GoExpected.MentionStatus)
			}
			values := func(terms []RelationshipTerm) []string {
				var out []string
				for _, term := range terms {
					out = append(out, term.Value)
				}
				return out
			}
			if item.GoExpected.AuthorToUser != nil {
				check("author relationship to user", result.AuthorRelationships != nil &&
					slices.Equal(values(result.AuthorRelationships.ToUser), *item.GoExpected.AuthorToUser))
			}
			if item.GoExpected.MentionToUser != nil {
				check("mention relationship to user", len(result.MentionRelationships) == 1 &&
					slices.Equal(values(result.MentionRelationships[0].ToUser), *item.GoExpected.MentionToUser))
			}
			if item.GoExpected.MentionToAuthor != nil {
				check("mention relationship to author", len(result.MentionRelationships) == 1 &&
					slices.Equal(values(result.MentionRelationships[0].ToAuthor), *item.GoExpected.MentionToAuthor))
			}
			if item.GoExpected.DocumentTypes != nil {
				check("document types", slices.Equal(result.Interpretation.DocumentTypes, *item.GoExpected.DocumentTypes))
			}
			if item.GoExpected.EmotionLabels != nil {
				var labels []string
				for _, item := range result.Interpretation.Emotions {
					labels = append(labels, item.Label)
				}
				check("emotion labels", slices.Equal(labels, *item.GoExpected.EmotionLabels))
			}
			if item.GoExpected.ResolvedPeriods != nil {
				periods := make([]string, 0, len(result.ResolvedTimeSuggestions))
				for _, suggestion := range result.ResolvedTimeSuggestions {
					periods = append(periods, suggestion.CalendarPeriod)
					check("resolved date provenance", suggestion.ReferenceDate == caseDate &&
						suggestion.CalendarVersion == RelativeCalendarVersion)
				}
				check("review-only resolved periods", slices.Equal(periods, *item.GoExpected.ResolvedPeriods) &&
					(len(periods) == 0 || result.Interpretation.Date == nil))
			}
			if item.GoExpected.Date != nil {
				var expected, actual any
				_ = json.Unmarshal(item.GoExpected.Date, &expected)
				encoded, _ := json.Marshal(result.Interpretation.Date)
				_ = json.Unmarshal(encoded, &actual)
				check("date", reflect.DeepEqual(expected, actual))
			}
		})
	}
}
