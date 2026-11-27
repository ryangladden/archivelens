package discoveryquery

import (
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func TestTranslateAssistedDatesAndEmotionRoleCues(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		configure func(*AssistedWorkerResult)
		wantMin   string
		wantMax   string
		wantCode  string
	}{
		{
			name: "explicit inclusive year range", query: "letters from 2020 through 2022",
			wantMin: "2020", wantMax: "2022", wantCode: "explicit_inclusive_date_range",
		},
		{
			name: "during year is inclusive", query: "letters during 2020",
			wantMin: "2020", wantMax: "2020", wantCode: "explicit_inclusive_date_range",
		},
		{
			name: "relative year remains unresolved", query: "letters from last year",
			configure: func(worker *AssistedWorkerResult) {
				worker.Interpretation.UnresolvedTimePhrases = []string{"last year"}
			},
			wantCode: "relative_or_ambiguous_date",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			worker := assistedWorker(test.query)
			if test.configure != nil {
				test.configure(&worker)
			}
			refreshAssistedInspection(&worker, test.query, "2026-02-03")
			proposal, err := TranslateAssistedProposal(test.query, "2026-02-03", worker, assistedOptions())
			if err != nil {
				t.Fatal(err)
			}
			if proposal.ProposedCriteria.Date.Min != test.wantMin || proposal.ProposedCriteria.Date.Max != test.wantMax {
				t.Fatalf("date criteria=%#v, want %q..%q", proposal.ProposedCriteria.Date, test.wantMin, test.wantMax)
			}
			found := false
			for _, field := range proposal.Fields {
				if field.Field == "date" && field.ReasonCode == test.wantCode {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing mapping trace %q: %#v", test.wantCode, proposal.Fields)
			}
		})
	}

	query := "letters about someone feeling sad"
	worker := assistedWorker(query)
	worker.Interpretation.Emotions = []discovery.TaxonomyIntent{{RequestedTerm: "sad", Label: "sadness", Match: "adjacent"}}
	refreshAssistedInspection(&worker, query, "2026-02-03")
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.ProposedCriteria.Feelings.Adjacent) > 0 {
		t.Fatalf("emotion about another person's feeling was applied: %#v", proposal.ProposedCriteria.Feelings)
	}
	foundRejected := false
	for _, field := range proposal.Fields {
		if field.Field == "feelings.adjacent_labels" && field.Status == "rejected" {
			foundRejected = true
		}
	}
	if !foundRejected {
		t.Fatalf("topic/tone distinction missing from trace: %#v", proposal.Fields)
	}
}

func TestTranslateAssistedRelationshipsRemainRoleAndDirectionBound(t *testing.T) {
	query := "letters mentioning my wife"
	worker := assistedWorker(query)
	worker.Interpretation.Mentioned = []discovery.PersonIntent{{RelationshipToAuthor: []string{"author's wife"}}}
	refreshAssistedInspection(&worker, query, "2026-02-03")
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatal(err)
	}
	if proposal.ProposedCriteria.Mentions.RelationshipToAuthor != "" {
		t.Fatalf("wrongly directed relation entered criteria: %#v", proposal.ProposedCriteria.Mentions)
	}
	found := false
	for _, field := range proposal.Fields {
		if field.Field == "mentions.relationship_to_author" && field.Status == "unresolved" && field.ReasonCode == "relationship_role_or_direction_unverified" {
			found = true
		}
	}
	if !found {
		t.Fatalf("direction conflict not visible: %#v", proposal.Fields)
	}
}

func TestTranslateAssistedRejectsOversizedInspectionAndIncompleteDecision(t *testing.T) {
	query := "letters about politics"
	worker := assistedWorker(query)
	worker.Inspection[0].Output = []byte(`{"large":"` + strings.Repeat("x", MaxAssistedInspectionBytes) + `"}`)
	if _, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions()); err == nil {
		t.Fatal("oversized inspection was accepted")
	}

	worker = assistedWorker(query)
	worker.DecisionComplete = false
	worker.Inspection[1].Output = []byte(`{"signal_calibration":"uncalibrated","threshold":0.7,"votes":[{"key":"theme_intent","status":"omitted"},{"key":"emotion_intent","status":"answered","signal":0.1}],"unrequested_answer_count":0}`)
	refreshAssistedInspection(&worker, query, "2026-02-03")
	// Reapply the omitted gate vote after refreshing the captured call payload.
	worker.Inspection[1].Output = []byte(`{"signal_calibration":"uncalibrated","threshold":0.7,"votes":[{"key":"theme_intent","status":"omitted"},{"key":"emotion_intent","status":"answered","signal":0.1}],"unrequested_answer_count":0}`)
	proposal, err := TranslateAssistedProposal(query, "2026-02-03", worker, assistedOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.ProposedCriteria.Themes.ExactLabels)+len(proposal.ProposedCriteria.Themes.Adjacent) != 0 ||
		len(proposal.ProposedCriteria.Feelings.ExactLabels)+len(proposal.ProposedCriteria.Feelings.Adjacent) != 0 {
		t.Fatal("incomplete decision stage entered taxonomy criteria")
	}
}
