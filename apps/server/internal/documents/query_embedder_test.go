package documents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkerQueryEmbedderSendsAuthenticatedQueryAndDecodesProfile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings/query" || r.Header.Get("Authorization") != "Bearer worker-secret" {
			t.Fatalf("unexpected worker request: path=%s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["query"] != "a letter" {
			t.Fatalf("unexpected query request body: %#v err=%v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"provider_type":"ollama","embedding_space_id":"archive-embed-v1","model":"nomic-embed-text","model_version":"sha256:model","configuration_version":"segment-content-v1","dimensions":2,"metric":"cosine","embedding":[0.1,0.2]}`))
	}))
	defer server.Close()

	result, err := NewWorkerQueryEmbedder(server.URL+"/", "worker-secret").EmbedQuery(context.Background(), "a letter")
	if err != nil || result.ModelVersion != "sha256:model" || result.EmbeddingSpaceID != "archive-embed-v1" || len(result.Embedding) != 2 {
		t.Fatalf("unexpected worker embedding result %#v err=%v", result, err)
	}
}

func TestWorkerQueryEmbedderDoesNotExposeUpstreamErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("sensitive provider response"))
	}))
	defer server.Close()

	if _, err := NewWorkerQueryEmbedder(server.URL, "worker-secret").EmbedQuery(context.Background(), "query"); err == nil || err.Error() == "sensitive provider response" {
		t.Fatalf("expected safe worker error, got %v", err)
	}
}
