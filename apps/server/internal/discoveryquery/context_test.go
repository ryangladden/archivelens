package discoveryquery

import (
	"math"
	"testing"
)

func validEmbeddingFixture() ContextEmbedding {
	vector := make([]float64, 768)
	vector[0] = 1
	return ContextEmbedding{ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "bge-m3", ModelVersion: "sha256:model", ConfigurationVersion: "segment-content-v1", Dimensions: 768, Metric: "cosine", Vector: vector}
}

func TestContextEmbeddingAcceptsQwen2560ProfileAndRejectsInvalidDimensions(t *testing.T) {
	profile := validEmbeddingFixture()
	profile.ProviderType = "openai"
	profile.Model = "qwen3-embedding"
	profile.Dimensions = 2560
	profile.Vector = make([]float64, profile.Dimensions)
	profile.Vector[0] = 1
	if !validContextEmbedding(profile) {
		t.Fatal("valid 2560-dimensional OpenAI-compatible profile rejected")
	}

	wrongLength := profile
	wrongLength.Vector = wrongLength.Vector[:2559]
	if validContextEmbedding(wrongLength) {
		t.Fatal("2560-dimensional profile accepted a vector with the wrong length")
	}

	unsupportedDimensions := profile
	unsupportedDimensions.Dimensions = 2561
	unsupportedDimensions.Vector = make([]float64, unsupportedDimensions.Dimensions)
	unsupportedDimensions.Vector[0] = 1
	if validContextEmbedding(unsupportedDimensions) {
		t.Fatal("unsupported vector dimensions accepted")
	}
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
		{"missing embedding space", func(p *ContextEmbedding) { p.EmbeddingSpaceID = "" }},
		{"invalid embedding space", func(p *ContextEmbedding) { p.EmbeddingSpaceID = "bad space" }},
		{"missing model version", func(p *ContextEmbedding) { p.ModelVersion = "" }},
		{"wrong configuration", func(p *ContextEmbedding) { p.ConfigurationVersion = "other" }},
		{"wrong metric", func(p *ContextEmbedding) { p.Metric = "l2" }},
		{"unsupported dimensions", func(p *ContextEmbedding) { p.Dimensions = 7 }},
		{"wrong vector length", func(p *ContextEmbedding) { p.Vector = p.Vector[:767] }},
		{"zero vector", func(p *ContextEmbedding) { p.Vector = make([]float64, 768) }},
		{"nonfinite vector", func(p *ContextEmbedding) { p.Vector[3] = math.NaN() }},
		{"infinite vector", func(p *ContextEmbedding) { p.Vector[3] = math.Inf(1) }},
		{"float32 overflow", func(p *ContextEmbedding) { p.Vector[3] = math.MaxFloat64 }},
		{"underflowed magnitude", func(p *ContextEmbedding) { p.Vector = make([]float64, 768); p.Vector[0] = math.SmallestNonzeroFloat64 }},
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
