package discovery

import (
	"math"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

func testANNEmbedding(dim int) documents.QueryEmbedding {
	vector := make([]float64, dim)
	vector[0] = 1
	return documents.QueryEmbedding{ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "nomic-embed-text", ModelVersion: "digest", ConfigurationVersion: "segment-content-v1", Dimensions: dim, Metric: "cosine", Embedding: vector}
}
func TestANNQueryRequiresSupportedExactFiniteProfile(t *testing.T) {
	for _, dim := range []int{768, 1024, 1536} {
		if err := (ANNQuery{Embedding: testANNEmbedding(dim)}).validate(); err != nil {
			t.Fatal("supported profile rejected", err)
		}
	}
	for _, change := range []func(*ANNQuery){
		func(q *ANNQuery) { q.Embedding.Dimensions = 769 },
		func(q *ANNQuery) { q.Embedding.Metric = "dot" },
		func(q *ANNQuery) { q.Embedding.ModelVersion = "" },
		func(q *ANNQuery) { q.Embedding.EmbeddingSpaceID = "" },
		func(q *ANNQuery) { q.Embedding.ConfigurationVersion = "different" },
		func(q *ANNQuery) { q.Embedding.ProviderType = "unknown" },
		func(q *ANNQuery) { q.Embedding.Embedding = q.Embedding.Embedding[:767] },
		func(q *ANNQuery) { q.Embedding.Embedding[0] = math.NaN() },
		func(q *ANNQuery) { q.Embedding.Embedding[0] = math.Inf(1) },
		func(q *ANNQuery) { q.Embedding.Embedding[0] = 0 },
		func(q *ANNQuery) { q.Date = &DateIntent{Before: str("1970-99-01")} },
	} {
		q := ANNQuery{Embedding: testANNEmbedding(768)}
		change(&q)
		if q.validate() == nil {
			t.Fatal("incompatible/stale/unbounded ANN input accepted")
		}
	}
}
