package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type failingRoundTrip func(*http.Request) (*http.Response, error)

func (f failingRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestWorkerParserTimeoutDoesNotLeakProviderOrQuery(t *testing.T) {
	parser := NewWorkerParser("https://private-provider.example", "service-secret")
	parser.client.Transport = failingRoundTrip(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := parser.Parse(ctx, "private query", "2026-11-06")
	if !errors.Is(err, ErrWorkerUnavailable) || strings.Contains(err.Error(), "private") {
		t.Fatal("worker timeout leaked a query or dependency detail")
	}
}

func TestWorkerParserAuthenticatesAndBoundsResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/discovery/interpret" || r.Header.Get("Authorization") != "Bearer service-secret" ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Error("unsafe worker request")
		}
		var requestBody struct {
			Query         string   `json:"query"`
			ReferenceDate string   `json:"reference_date"`
			Relationships []string `json:"relationship_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil ||
			requestBody.Query != "west" || requestBody.ReferenceDate != "2026-11-06" || len(requestBody.Relationships) < 60 || !strings.Contains(strings.Join(requestBody.Relationships, ","), "grandfather") {
			t.Error("Go did not send the same captured UTC query date to the worker")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"interpretation_version":"discovery-interpretation-v8","emotion_taxonomy_version":"emotions-v2","theme_taxonomy_version":"themes-v3","taxonomy_hash":"9ac77c03466f67c59bfb040dc43de223ccc66b927c157920b7eceab975ede3f5","model_provider":"ollama","decision_model_provider":"ollama","model":"test","model_version":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","decision_model":"test-decision","decision_model_version":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","gate_yes_threshold":0.5,"interpretation":{"semantic_query":"west"}}`))
	}))
	defer server.Close()
	result, err := NewWorkerParser(server.URL+"/", "service-secret").Parse(context.Background(), "west", "2026-11-06")
	if err != nil || result.Interpretation.SemanticQuery != "west" {
		t.Fatalf("worker parse failed: %v", err)
	}
	if _, err := NewWorkerParser(server.URL, "service-secret").Parse(context.Background(), "west", "invalid-date"); !errors.Is(err, ErrInvalidInterpretation) {
		t.Fatal("invalid reference date reached the worker")
	}
}

func TestWorkerParserRejectsMalformedOrPrivateProviderOutput(t *testing.T) {
	for _, response := range []struct {
		status int
		body   string
	}{
		{500, "private provider response"},
		{200, `{"model":"test","secret":"private response"}`},
		{200, `{"model":"test","model":"private response"}`},
		{200, `{"interpretation":{"semantic_query":"west","semantic_query":"private response"}}`},
		{200, `{"interpretation":{"author":{"name":"Ada","person_id":"private query"}}}`},
		{200, strings.Repeat("x", 70<<10)},
		{200, `{"model":"test"}{"model":"test"}`},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(response.status)
			_, _ = w.Write([]byte(response.body))
		}))
		_, err := NewWorkerParser(server.URL, "secret").Parse(context.Background(), "private query", "2026-11-06")
		server.Close()
		if !errors.Is(err, ErrWorkerUnavailable) && !errors.Is(err, ErrInvalidInterpretation) {
			t.Fatalf("malformed output not rejected: %v", err)
		}
		if strings.Contains(err.Error(), "private") {
			t.Fatal("worker output or query leaked in error")
		}
	}
}
