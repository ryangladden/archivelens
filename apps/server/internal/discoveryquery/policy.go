package discoveryquery

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
)

var ErrInvalidPolicy = errors.New("invalid Discovery query policy")

type Policy struct {
	Version      string `json:"version"`
	ScoreVersion string `json:"score_version"`
	Limits       struct {
		PageSize                      int `json:"page_size"`
		MaxEligibleDocuments          int `json:"max_eligible_documents"`
		MaxPersonEvidenceRows         int `json:"max_person_evidence_rows"`
		MaxClassificationDocuments    int `json:"max_classification_documents"`
		MaxClassificationEvidenceRows int `json:"max_classification_evidence_rows"`
		MaxNamesPerRole               int `json:"max_names_per_role"`
		MaxMentionRelationshipsToUser int `json:"max_mention_relationships_to_user"`
		MaxAdjacentLabelsPerKind      int `json:"max_adjacent_labels_per_kind"`
		MaxContextChars               int `json:"max_context_chars"`
		MaxContextDocuments           int `json:"max_context_documents"`
		MaxContextSegments            int `json:"max_context_segments"`
		SQLQueryTimeoutMS             int `json:"sql_query_timeout_ms"`
	} `json:"limits"`
	Date struct {
		NearWindowYears int `json:"near_window_years"`
	} `json:"date"`
	Weights struct {
		Author  float64 `json:"author"`
		Mention float64 `json:"mention"`
		Date    float64 `json:"date"`
		Feeling struct {
			Exact    float64 `json:"exact"`
			Adjacent float64 `json:"adjacent"`
		} `json:"feeling"`
		Theme struct {
			Exact    float64 `json:"exact"`
			Adjacent float64 `json:"adjacent"`
		} `json:"theme"`
		Medium       float64 `json:"medium"`
		DocumentType float64 `json:"document_type"`
		Context      float64 `json:"context"`
	} `json:"weights"`
	Context struct {
		ProvisionalMinCosineSimilarity     float64 `json:"provisional_min_cosine_similarity"`
		RequiresProfileValidationBeforeUse bool    `json:"requires_profile_validation_before_use"`
	} `json:"context"`
}

func LoadPolicy(reader io.Reader) (Policy, error) {
	data, err := io.ReadAll(io.LimitReader(reader, (64<<10)+1))
	if err != nil || len(data) > 64<<10 || !json.Valid(data) || duplicateJSONKeys(data) != nil {
		return Policy{}, ErrInvalidPolicy
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var p Policy
	if decoder.Decode(&p) != nil || decoder.Decode(new(any)) != io.EOF || p.Validate() != nil {
		return Policy{}, ErrInvalidPolicy
	}
	return p, nil
}
func (p Policy) Validate() error {
	if p.Version != "discovery-query-v1-draft" || p.ScoreVersion != "discovery-score-v1-increment-4" ||
		p.Limits.PageSize != 20 || p.Limits.MaxEligibleDocuments < 1 || p.Limits.MaxEligibleDocuments > 10000 ||
		p.Limits.MaxPersonEvidenceRows < 1 || p.Limits.MaxPersonEvidenceRows > 100000 ||
		p.Limits.MaxClassificationDocuments < 1 || p.Limits.MaxClassificationDocuments > 100000 ||
		p.Limits.MaxClassificationEvidenceRows < 1 || p.Limits.MaxClassificationEvidenceRows > 100000 ||
		p.Limits.MaxNamesPerRole < 1 || p.Limits.MaxNamesPerRole > 100 || p.Limits.MaxMentionRelationshipsToUser < 1 || p.Limits.MaxMentionRelationshipsToUser > 100 ||
		p.Limits.MaxAdjacentLabelsPerKind < 1 || p.Limits.MaxAdjacentLabelsPerKind > 100 || p.Limits.MaxContextChars < 1 || p.Limits.MaxContextChars > 4096 ||
		p.Limits.MaxContextDocuments < 1 || p.Limits.MaxContextDocuments > 100000 || p.Limits.MaxContextSegments < 1 || p.Limits.MaxContextSegments > 1000000 ||
		p.Limits.SQLQueryTimeoutMS < 100 || p.Limits.SQLQueryTimeoutMS > 60000 ||
		p.Date.NearWindowYears < 1 || p.Date.NearWindowYears > 100 {
		return ErrInvalidPolicy
	}
	weights := []float64{p.Weights.Author, p.Weights.Mention, p.Weights.Date, p.Weights.Feeling.Exact, p.Weights.Feeling.Adjacent, p.Weights.Theme.Exact, p.Weights.Theme.Adjacent, p.Weights.Medium, p.Weights.DocumentType, p.Weights.Context}
	for _, w := range weights {
		if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
			return ErrInvalidPolicy
		}
	}
	if p.Weights.Feeling.Adjacent > p.Weights.Feeling.Exact || p.Weights.Theme.Adjacent > p.Weights.Theme.Exact ||
		p.Weights.Author+p.Weights.Mention+p.Weights.Date+p.Weights.Feeling.Exact+p.Weights.Theme.Exact+p.Weights.Medium+p.Weights.DocumentType+p.Weights.Context != 100 ||
		math.IsNaN(p.Context.ProvisionalMinCosineSimilarity) || math.IsInf(p.Context.ProvisionalMinCosineSimilarity, 0) || p.Context.ProvisionalMinCosineSimilarity < -1 || p.Context.ProvisionalMinCosineSimilarity >= 1 || !p.Context.RequiresProfileValidationBeforeUse {
		return ErrInvalidPolicy
	}
	return nil
}
