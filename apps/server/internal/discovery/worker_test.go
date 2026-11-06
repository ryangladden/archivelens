package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkerParserAuthenticatesAndBoundsResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/discovery/interpret" || r.Header.Get("Authorization") != "Bearer service-secret" ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Error("unsafe worker request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"interpretation_version":"discovery-interpretation-v1","emotion_taxonomy_version":"emotions-v2","theme_taxonomy_version":"themes-v2","model":"test","model_version":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","interpretation":{"semantic_query":"west"}}`))
	}))
	defer server.Close()
	result, err := NewWorkerParser(server.URL+"/", "service-secret").Parse(context.Background(), "west")
	if err != nil || result.Interpretation.SemanticQuery != "west" {
		t.Fatalf("worker parse failed: %v", err)
	}
}

func TestWorkerParserRejectsMalformedOrPrivateProviderOutput(t *testing.T) {
	for _, response := range []struct {
		status int
		body   string
	}{
		{500, "private provider response"},
		{200, `{"model":"test","secret":"private response"}`},
		{200, strings.Repeat("x", 70<<10)},
		{200, `{"model":"test"}{"model":"test"}`},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(response.status)
			_, _ = w.Write([]byte(response.body))
		}))
		_, err := NewWorkerParser(server.URL, "secret").Parse(context.Background(), "private query")
		server.Close()
		if !errors.Is(err, ErrWorkerUnavailable) && !errors.Is(err, ErrInvalidInterpretation) {
			t.Fatalf("malformed output not rejected: %v", err)
		}
		if strings.Contains(err.Error(), "private") {
			t.Fatal("worker output or query leaked in error")
		}
	}
}
