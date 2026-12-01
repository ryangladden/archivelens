package discoveryquery

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type suggestionRoundTrip func(*http.Request) (*http.Response, error)

func (f suggestionRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type brokenSuggestionBody struct{ cause error }

func (b brokenSuggestionBody) Read([]byte) (int, error) { return 0, b.cause }
func (b brokenSuggestionBody) Close() error             { return nil }

func TestAssistedWorkerFailureKeepsCauseAndStableClassification(t *testing.T) {
	secret := "secret-query-worker-url-token"
	cause := errors.New(secret)
	for _, tc := range []struct {
		name     string
		status   int
		body     io.ReadCloser
		failure  error
		category string
		sentinel error
	}{
		{"rejected", 422, io.NopCloser(strings.NewReader(secret)), nil, "rejected", ErrAssistedWorkerUnavailable},
		{"unauthorized", 401, io.NopCloser(strings.NewReader(secret)), nil, "unauthorized", ErrAssistedWorkerUnavailable},
		{"outage", 503, io.NopCloser(strings.NewReader(secret)), nil, "unavailable", ErrAssistedWorkerUnavailable},
		{"transport", 0, nil, cause, "transport", ErrAssistedWorkerUnavailable},
		{"timeout", 0, nil, context.DeadlineExceeded, "timeout", ErrAssistedWorkerUnavailable},
		{"read", 200, brokenSuggestionBody{cause}, nil, "unavailable", ErrInvalidAssistedProposal},
		{"decode", 200, io.NopCloser(strings.NewReader(`{"private":"` + secret + `"}`)), nil, "unavailable", ErrInvalidAssistedProposal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewAssistedWorkerParser("http://secret-query-worker-url-token", "private-token")
			p.client.Transport = suggestionRoundTrip(func(*http.Request) (*http.Response, error) {
				if tc.failure != nil {
					return nil, tc.failure
				}
				return &http.Response{StatusCode: tc.status, Body: tc.body, Header: make(http.Header)}, nil
			})
			_, err := p.Propose(context.Background(), secret, "2026-11-06")
			var failure *diagnostics.WorkerHTTPFailure
			if !errors.Is(err, tc.sentinel) || !errors.As(err, &failure) || failure.Operation != "discovery_suggestions" || failure.Category != tc.category || failure.Status != tc.status || !strings.Contains(diagnostics.Location(err), "internal/discoveryquery/assisted_worker.go:") {
				t.Fatalf("unexpected classification: type=%T failure=%+v origin=%q", err, failure, diagnostics.Location(err))
			}
			if tc.failure != nil || tc.name == "read" {
				expected := tc.failure
				if tc.name == "read" {
					expected = cause
				}
				if !errors.Is(err, expected) {
					t.Fatal("original cause lost")
				}
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatal("worker failure exposed private data")
			}
		})
	}
}
