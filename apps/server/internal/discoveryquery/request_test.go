package discoveryquery

import (
	"encoding/json"
	"fmt"
	"testing"
)

func queryTestPolicy() Policy {
	p := Policy{}
	p.Version = "discovery-query-v1-draft"
	p.ScoreVersion = "discovery-score-v1-increment-4"
	p.Limits.PageSize = 20
	p.Limits.MaxEligibleDocuments = 1000
	p.Limits.MaxPersonEvidenceRows = 10000
	p.Limits.MaxClassificationDocuments = 10000
	p.Limits.MaxClassificationEvidenceRows = 10000
	p.Limits.MaxNamesPerRole = 12
	p.Limits.MaxMentionRelationshipsToUser = 12
	p.Limits.MaxAdjacentLabelsPerKind = 12
	p.Limits.MaxContextChars = 512
	p.Limits.MaxContextDocuments = 500
	p.Limits.MaxContextSegments = 5000
	p.Limits.SQLQueryTimeoutMS = 5000
	p.Date.NearWindowYears = 5
	p.Weights.Author = 20
	p.Weights.Mention = 15
	p.Weights.Date = 5
	p.Weights.Feeling.Exact = 15
	p.Weights.Feeling.Adjacent = 5
	p.Weights.Theme.Exact = 15
	p.Weights.Theme.Adjacent = 5
	p.Weights.Medium = 5
	p.Weights.DocumentType = 5
	p.Weights.Context = 20
	p.Context.RequiresProfileValidationBeforeUse = true
	return p
}
func TestRequestRejectsDuplicateUnknownMalformedAndInvertedOptions(t *testing.T) {
	policy := queryTestPolicy()
	emotion := map[string]bool{"excited": true, "anxious": true}
	themes := map[string]bool{"migration_displacement": true}
	rels := map[string]bool{"brother": true}
	base := map[string]any{"version": "discovery-query-v1", "criteria": map[string]any{"document_type": "letter"}}
	raw, _ := json.Marshal(base)
	if _, _, _, err := ParseRequest(raw, policy, emotion, themes, rels); err != nil {
		t.Fatal("supported dropdown option rejected", err)
	}
	for _, body := range []string{
		`{"version":"discovery-query-v1","version":"x","criteria":{"document_type":"letter"}}`,
		`{"version":"discovery-query-v1","criteria":{"document_type":"letter","unexpected":1}}`,
		`{"version":"discovery-query-v1","criteria":{"date":{"min":"2022","max":"2021"}}}`,
		`{"version":"discovery-query-v1","criteria":{"document_type":"letter","feelings":{"exact":"invented"}}}`,
		`{"version":"discovery-query-v1","criteria":{"document_type":"letter","authors":{"names":["Ryan","ryan"]}}}`,
	} {
		if _, _, _, err := ParseRequest([]byte(body), policy, emotion, themes, rels); err == nil {
			t.Fatal("invalid request accepted", body)
		}
	}
}
func TestRequestSupportsBackwardCompatibleAndMultiExactTaxonomyLabels(t *testing.T) {
	policy := queryTestPolicy()
	emotions := map[string]bool{"excited": true, "hopeful": true, "anxious": true, "sadness": true}
	themes := map[string]bool{"family_life": true, "political_civic_life": true, "war_military_service": true}
	legacy, _, _, err := ParseRequest([]byte(`{"version":"discovery-query-v1","criteria":{"feelings":{"exact":"excited"}}}`), policy, emotions, themes, map[string]bool{})
	if err != nil || legacy.Criteria.Feelings.Exact != "excited" {
		t.Fatalf("legacy singular exact request changed behavior: %#v %v", legacy.Criteria.Feelings, err)
	}
	multi, _, _, err := ParseRequest([]byte(`{"version":"discovery-query-v1","criteria":{"feelings":{"exact_labels":["excited","hopeful"],"adjacent":["anxious","sadness"]},"themes":{"exact_labels":["family_life","political_civic_life"],"adjacent":["war_military_service"]}}}`), policy, emotions, themes, map[string]bool{})
	if err != nil || len(multi.Criteria.Feelings.ExactLabels) != 2 || len(multi.Criteria.Feelings.Adjacent) != 2 || len(multi.Criteria.Themes.ExactLabels) != 2 {
		t.Fatalf("multiple exact/adjacent taxonomy selections rejected: %#v %v", multi.Criteria, err)
	}
	for _, body := range []string{
		`{"version":"discovery-query-v1","criteria":{"feelings":{"exact_labels":["excited","excited"]}}}`,
		`{"version":"discovery-query-v1","criteria":{"feelings":{"exact_labels":["excited"],"adjacent":["excited"]}}}`,
		`{"version":"discovery-query-v1","criteria":{"feelings":{"exact":"excited","exact_labels":["hopeful"]}}}`,
		`{"version":"discovery-query-v1","criteria":{"themes":{"exact_labels":["family_life","invented"]}}}`,
	} {
		if _, _, _, err := ParseRequest([]byte(body), policy, emotions, themes, map[string]bool{}); err == nil {
			t.Fatalf("conflicting or invalid taxonomy request accepted: %s", body)
		}
	}
	options := map[string]bool{}
	labels := make([]string, 14)
	for i := range labels {
		labels[i] = fmt.Sprintf("label_%02d", i)
		options[labels[i]] = true
	}
	if validTaxonomy("", labels, nil, policy.Limits.MaxAdjacentLabelsPerKind, options) {
		t.Fatal("exact taxonomy selections exceeded the existing bounded total")
	}
}

func TestRequestServesContextAlongsideOtherSupportedCriteria(t *testing.T) {
	request, unserved, _, err := ParseRequest([]byte(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Alex"]},"context":"a checked passage"}}`), queryTestPolicy(), map[string]bool{}, map[string]bool{}, map[string]bool{})
	if err != nil || len(unserved) != 0 || request.Criteria.Context != "a checked passage" {
		t.Fatalf("context criterion is not served: %#v %v", unserved, err)
	}
}

func TestRequestServesPersonCriteriaAndKeepsUnsupportedCriteriaUnserved(t *testing.T) {
	body := []byte(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Alex","Private alias"],"relationship_to_user":"sister"},"mentions":{"names":["Sam"],"relationship_to_author":"brother","relationships_to_user":["friend","wife"]},"feelings":{"exact":"excited"}}}`)
	request, unserved, _, err := ParseRequest(body, queryTestPolicy(), map[string]bool{"excited": true}, map[string]bool{}, map[string]bool{"sister": true, "brother": true, "friend": true, "wife": true})
	if err != nil || len(unserved) != 0 || len(request.Criteria.Authors.Names) != 2 || len(request.Criteria.Mentions.RelationshipsToUser) != 2 {
		t.Fatal("Person and taxonomy evidence should be served independently of unsupported criteria")
	}
}

func TestPersonEvidenceStatusesRequireCompletenessForNegativeMatch(t *testing.T) {
	for _, test := range []struct {
		matched  bool
		complete bool
		want     string
	}{
		{matched: true, complete: true, want: personStatusMatched},
		{matched: false, complete: true, want: personStatusNoVerifiedMatch},
		{matched: false, complete: false, want: personStatusUnknown},
	} {
		if got := personEvidenceStatus(test.matched, test.complete); got != test.want {
			t.Fatalf("Person evidence status = %q, want %q", got, test.want)
		}
	}
}

func TestRequestMarksKnownButUnsupportedSelections(t *testing.T) {
	r, unserved, date, err := ParseRequest([]byte(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Ryan"]},"feelings":{"exact":"excited"},"medium":"script","document_type":"audio"}}`), queryTestPolicy(), map[string]bool{"excited": true}, map[string]bool{}, map[string]bool{})
	if err != nil || len(unserved) != 2 || r.Criteria.Authors.Names[0] != "Ryan" || date.MinStart != nil {
		t.Fatal("unsupported options weren't disclosed", unserved, err)
	}
	unservedKinds := map[string]bool{}
	for _, item := range unserved {
		unservedKinds[item.Criterion] = true
	}
	if !unservedKinds["medium"] || !unservedKinds["document_type"] {
		t.Fatal("taxonomy criteria should be served while future medium/type remain disclosed")
	}
	for _, item := range unserved {
		if item.Criterion == "authors.names" {
			t.Fatal("Person-name criterion remains marked unserved")
		}
	}
}
