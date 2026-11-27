package discoveryquery

import (
	"math"
	"testing"
)

func validEmbeddingFixture() ContextEmbedding {
	vector := make([]float64, 768)
	vector[0] = 1
	return ContextEmbedding{ProviderType: "ollama", Model: "bge-m3", ModelVersion: "sha256:model", ConfigurationVersion: "segment-content-v1", Dimensions: 768, Metric: "cosine", Vector: vector}
}

func TestContextEmbeddingProfileAndVectorValidation(t *testing.T) {
	profile := validEmbeddingFixture()
	if !validContextEmbedding(profile) {
		t.Fatal("valid checked query profile rejected")
	}
	cases := []struct {
		name   string
		mutate func(*ContextEmbedding)
	}{
		{"unsupported provider", func(p *ContextEmbedding) { p.ProviderType = "custom" }},
		{"missing model", func(p *ContextEmbedding) { p.Model = "" }},
		{"missing model version", func(p *ContextEmbedding) { p.ModelVersion = "" }},
		{"wrong configuration", func(p *ContextEmbedding) { p.ConfigurationVersion = "other" }},
		{"wrong metric", func(p *ContextEmbedding) { p.Metric = "l2" }},
		{"unsupported dimensions", func(p *ContextEmbedding) { p.Dimensions = 7 }},
		{"wrong vector length", func(p *ContextEmbedding) { p.Vector = p.Vector[:767] }},
		{"zero vector", func(p *ContextEmbedding) { p.Vector = make([]float64, 768) }},
		{"nonfinite vector", func(p *ContextEmbedding) { p.Vector[3] = math.NaN() }},
		{"infinite vector", func(p *ContextEmbedding) { p.Vector[3] = math.Inf(1) }},
		{"float32 overflow", func(p *ContextEmbedding) { p.Vector[3] = math.MaxFloat64 }},
		{"underflowed magnitude", func(p *ContextEmbedding) { p.Vector = make([]float64,768); p.Vector[0] = math.SmallestNonzeroFloat64 }},
		{"control in model profile", func(p *ContextEmbedding) { p.ModelVersion = "bad\nprofile" }},
		{"padded model profile", func(p *ContextEmbedding) { p.Model = " bge-m3" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := validEmbeddingFixture()
			tc.mutate(&candidate)
			if validContextEmbedding(candidate) {
				t.Fatal("invalid worker profile/vector accepted")
			}
		})
	}
}
