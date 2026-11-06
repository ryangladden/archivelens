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
	"sort"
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

func TestPhase1ReplayAcceptsFullyAnnotatedSyntheticGoOutcome(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{DocumentTypes: []string{"letter"}}
	body, err := json.Marshal(worker)
	if err != nil {
		t.Fatal(err)
	}
	full := map[string]any{
		"author_name": nil, "mentioned_names": []string{}, "document_types": []string{"letter"},
		"date": nil, "semantic_query": "", "unsupported_medium_phrases": []string{},
		"unresolved_time_phrases": []string{}, "self_authorship_phrase": nil,
		"emotion_labels": []string{}, "theme_labels": []string{}, "emotion_matches": [][]string{},
		"theme_matches": [][]string{}, "author_status": "absent",
		"mention_statuses": []string{}, "author_to_user": []string{}, "mention_to_user_all": [][]string{},
		"mention_to_author_all": [][]string{}, "resolved_periods": []string{},
		"required_clarifications": []string{}, "forbidden_clarifications": []string{}, "clarifications": []string{},
	}
	observations := make([]map[string]any, 8)
	for index := range observations {
		observations[index] = map[string]any{"query": "letter", "reference_date": "2026-11-06",
			"worker": json.RawMessage(body), "go_expected": full, "worker_mismatches": []string{}}
	}
	data, err := json.Marshal(map[string]any{"case_count": len(observations), "observations": observations})
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/evaluation.json"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISCOVERY_PHASE1_EVAL_FILE", path)
	TestPhase1AnnotatedWorkerObservations(t)
}

func TestPhase1ReplayChecksGoApprovedExactThemeMapping(t *testing.T) {
	worker := sample()
	worker.Interpretation = Interpretation{DocumentTypes: []string{"letter"}, Themes: []TaxonomyIntent{
		{RequestedTerm: "politics", Label: "political_civic_life", Match: "exact", Reason: "requested subject"},
	}}
	body, err := json.Marshal(worker)
	if err != nil {
		t.Fatal(err)
	}
	full := map[string]any{
		"author_name": nil, "mentioned_names": []string{}, "document_types": []string{"letter"},
		"date": nil, "semantic_query": "", "unsupported_medium_phrases": []string{},
		"unresolved_time_phrases": []string{}, "self_authorship_phrase": nil,
		"emotion_labels": []string{}, "theme_labels": []string{"political_civic_life"},
		"emotion_matches": [][]string{}, "theme_matches": [][]string{{"politics", "political_civic_life", "exact"}},
		"author_status": "absent", "mention_statuses": []string{}, "author_to_user": []string{},
		"mention_to_user_all": [][]string{}, "mention_to_author_all": [][]string{}, "resolved_periods": []string{},
		"required_clarifications": []string{}, "forbidden_clarifications": []string{}, "clarifications": []string{},
	}
	observations := make([]map[string]any, 8)
	for index := range observations {
		observations[index] = map[string]any{"query": "letter about politics", "reference_date": "2026-11-06",
			"worker": json.RawMessage(body), "go_expected": full, "worker_mismatches": []string{}}
	}
	data, err := json.Marshal(map[string]any{"case_count": len(observations), "observations": observations})
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/evaluation.json"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISCOVERY_PHASE1_EVAL_FILE", path)
	TestPhase1AnnotatedWorkerObservations(t)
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
		ExactClarifications     *[]string       `json:"clarifications"`
		ForbiddenClarifications []string        `json:"forbidden_clarifications"`
		AuthorStatus            *string         `json:"author_status"`
		MentionStatus           *string         `json:"mention_status"`
		MentionStatuses         *[]string       `json:"mention_statuses"`
		AuthorName              json.RawMessage `json:"author_name"`
		MentionedNames          *[]*string      `json:"mentioned_names"`
		AuthorToUser            *[]string       `json:"author_to_user"`
		MentionToUser           *[]string       `json:"mention_to_user"`
		MentionToAuthor         *[]string       `json:"mention_to_author"`
		MentionToUserAll        *[][]string     `json:"mention_to_user_all"`
		MentionToAuthorAll      *[][]string     `json:"mention_to_author_all"`
		DocumentTypes           *[]string       `json:"document_types"`
		EmotionLabels           *[]string       `json:"emotion_labels"`
		ThemeLabels             *[]string       `json:"theme_labels"`
		EmotionMatches          *[][]string     `json:"emotion_matches"`
		ThemeMatches            *[][]string     `json:"theme_matches"`
		SemanticQuery           *string         `json:"semantic_query"`
		UnsupportedMedium       *[]string       `json:"unsupported_medium_phrases"`
		UnresolvedTime          *[]string       `json:"unresolved_time_phrases"`
		SelfAuthorshipPhrase    json.RawMessage `json:"self_authorship_phrase"`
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
			for range item.WorkerMismatches {
				// The export is untrusted local input: never print an arbitrary
				// mismatch field that could contain query text or provider output.
				t.Error("worker field mismatched annotation")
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
				check("required clarification", codes[code])
			}
			for _, code := range item.GoExpected.ForbiddenClarifications {
				check("forbidden clarification", !codes[code])
			}
			if item.GoExpected.ExactClarifications != nil {
				actual := make([]string, 0, len(codes))
				for code := range codes {
					actual = append(actual, code)
				}
				sort.Strings(actual)
				expected := append([]string{}, *item.GoExpected.ExactClarifications...)
				sort.Strings(expected)
				check("exact clarifications", slices.Equal(actual, expected))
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
			if item.GoExpected.MentionStatuses != nil {
				statuses := make([]string, 0, len(result.MentionMatches))
				for _, match := range result.MentionMatches {
					statuses = append(statuses, match.Status)
				}
				check("mention statuses", slices.Equal(statuses, *item.GoExpected.MentionStatuses))
			}
			if item.GoExpected.AuthorName != nil {
				var expected *string
				if err := json.Unmarshal(item.GoExpected.AuthorName, &expected); err != nil {
					t.Fatal("invalid Go author-name annotation")
				}
				var actual *string
				if result.Interpretation.Author != nil {
					actual = result.Interpretation.Author.Name
				}
				check("author name", reflect.DeepEqual(expected, actual))
			}
			if item.GoExpected.MentionedNames != nil {
				names := make([]*string, 0, len(result.Interpretation.Mentioned))
				for _, mention := range result.Interpretation.Mentioned {
					names = append(names, mention.Name)
				}
				check("mentioned names", reflect.DeepEqual(names, *item.GoExpected.MentionedNames))
			}
			values := func(terms []RelationshipTerm) []string {
				out := make([]string, 0, len(terms))
				for _, term := range terms {
					out = append(out, term.Value)
				}
				return out
			}
			if item.GoExpected.AuthorToUser != nil {
				terms := []RelationshipTerm{}
				if result.AuthorRelationships != nil {
					terms = result.AuthorRelationships.ToUser
				}
				check("author relationship to user", slices.Equal(values(terms), *item.GoExpected.AuthorToUser))
			}
			if item.GoExpected.MentionToUser != nil {
				check("mention relationship to user", len(result.MentionRelationships) == 1 &&
					slices.Equal(values(result.MentionRelationships[0].ToUser), *item.GoExpected.MentionToUser))
			}
			if item.GoExpected.MentionToAuthor != nil {
				check("mention relationship to author", len(result.MentionRelationships) == 1 &&
					slices.Equal(values(result.MentionRelationships[0].ToAuthor), *item.GoExpected.MentionToAuthor))
			}
			if item.GoExpected.MentionToUserAll != nil || item.GoExpected.MentionToAuthorAll != nil {
				toUser, toAuthor := make([][]string, 0, len(result.MentionRelationships)), make([][]string, 0, len(result.MentionRelationships))
				for _, group := range result.MentionRelationships {
					toUser = append(toUser, values(group.ToUser))
					toAuthor = append(toAuthor, values(group.ToAuthor))
				}
				if item.GoExpected.MentionToUserAll != nil {
					check("all mention relationships to user", reflect.DeepEqual(toUser, *item.GoExpected.MentionToUserAll))
				}
				if item.GoExpected.MentionToAuthorAll != nil {
					check("all mention relationships to author", reflect.DeepEqual(toAuthor, *item.GoExpected.MentionToAuthorAll))
				}
			}
			if item.GoExpected.DocumentTypes != nil {
				check("document types", slices.Equal(result.Interpretation.DocumentTypes, *item.GoExpected.DocumentTypes))
			}
			if item.GoExpected.EmotionLabels != nil || item.GoExpected.ThemeLabels != nil {
				emotions, themes := []string{}, []string{}
				for _, item := range result.Interpretation.Emotions {
					emotions = append(emotions, item.Label)
				}
				for _, item := range result.Interpretation.Themes {
					themes = append(themes, item.Label)
				}
				if item.GoExpected.EmotionLabels != nil {
					check("emotion labels", slices.Equal(emotions, *item.GoExpected.EmotionLabels))
				}
				if item.GoExpected.ThemeLabels != nil {
					check("theme labels", slices.Equal(themes, *item.GoExpected.ThemeLabels))
				}
			}
			if item.GoExpected.EmotionMatches != nil || item.GoExpected.ThemeMatches != nil {
				mapping := func(items []TaxonomyIntent) [][]string {
					triples := make([][]string, 0, len(items))
					for _, intent := range items {
						triples = append(triples, []string{intent.RequestedTerm, intent.Label, intent.Match})
					}
					return triples
				}
				if item.GoExpected.EmotionMatches != nil {
					check("emotion intent mapping", reflect.DeepEqual(mapping(result.Interpretation.Emotions), *item.GoExpected.EmotionMatches))
				}
				if item.GoExpected.ThemeMatches != nil {
					check("theme intent mapping", reflect.DeepEqual(mapping(result.Interpretation.Themes), *item.GoExpected.ThemeMatches))
				}
			}
			if item.GoExpected.SemanticQuery != nil {
				check("semantic context", result.Interpretation.SemanticQuery == *item.GoExpected.SemanticQuery)
			}
			if item.GoExpected.UnsupportedMedium != nil {
				check("unsupported medium phrases", slices.Equal(result.Interpretation.UnsupportedMediumPhrases, *item.GoExpected.UnsupportedMedium))
			}
			if item.GoExpected.UnresolvedTime != nil {
				check("unresolved time phrases", slices.Equal(result.Interpretation.UnresolvedTimePhrases, *item.GoExpected.UnresolvedTime))
			}
			if item.GoExpected.SelfAuthorshipPhrase != nil {
				var expected *string
				if err := json.Unmarshal(item.GoExpected.SelfAuthorshipPhrase, &expected); err != nil {
					t.Fatal("invalid Go self-authorship annotation")
				}
				check("self-authorship phrase", reflect.DeepEqual(expected, result.Interpretation.SelfAuthorshipPhrase))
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
