package discoveryquery

import (
	"encoding/json"
	"testing"
)

func queryTestPolicy() Policy {
	p := Policy{}
	p.Version = "discovery-query-v1-draft"
	p.ScoreVersion = "discovery-score-v1-draft"
	p.Limits.PageSize = 20
	p.Limits.MaxEligibleDocuments = 1000
	p.Limits.MaxNamesPerRole = 12
	p.Limits.MaxMentionRelationshipsToUser = 12
	p.Limits.MaxAdjacentLabelsPerKind = 12
	p.Limits.MaxContextChars = 512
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
func TestRequestMarksKnownButUnsupportedSelections(t *testing.T) {
	r, unserved, date, err := ParseRequest([]byte(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Ryan"]},"feelings":{"exact":"excited"},"medium":"script","document_type":"audio"}}`), queryTestPolicy(), map[string]bool{"excited": true}, map[string]bool{}, map[string]bool{})
	if err != nil || len(unserved) != 4 || r.Criteria.Authors.Names[0] != "Ryan" || date.MinStart != nil {
		t.Fatal("supported vocabularies weren't disclosed as unserved", unserved, err)
	}
}
