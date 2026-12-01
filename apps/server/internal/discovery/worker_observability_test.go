package discovery

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type brokenInterpretBody struct{ cause error }

func (b brokenInterpretBody) Read([]byte) (int, error) { return 0, b.cause }
func (b brokenInterpretBody) Close() error             { return nil }

func TestInterpretWorkerFailureKeepsCauseAndStableClassification(t *testing.T) {
	secret := "private-provider-url-token-query"
	cause := errors.New(secret)
	for _, tc := range []struct {
		name     string
		status   int
		body     io.ReadCloser
		failure  error
		category string
		sentinel error
	}{
		{"rejected", 422, io.NopCloser(strings.NewReader(secret)), nil, "rejected", ErrWorkerUnavailable},
		{"unauthorized", 403, io.NopCloser(strings.NewReader(secret)), nil, "unauthorized", ErrWorkerUnavailable},
		{"outage", 503, io.NopCloser(strings.NewReader(secret)), nil, "unavailable", ErrWorkerUnavailable},
		{"transport", 0, nil, cause, "transport", ErrWorkerUnavailable},
		{"timeout", 0, nil, context.DeadlineExceeded, "timeout", ErrWorkerUnavailable},
		{"read", 200, brokenInterpretBody{cause}, nil, "unavailable", ErrInvalidInterpretation},
		{"decode", 200, io.NopCloser(strings.NewReader(`{"private":"` + secret + `"}`)), nil, "unavailable", ErrInvalidInterpretation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewWorkerParser("http://private-provider-url-token-query", "private-token")
			p.client.Transport = failingRoundTrip(func(*http.Request) (*http.Response, error) {
				if tc.failure != nil {
					return nil, tc.failure
				}
				return &http.Response{StatusCode: tc.status, Body: tc.body, Header: make(http.Header)}, nil
			})
			_, err := p.Parse(context.Background(), secret, "2026-11-06")
			var failure *diagnostics.WorkerHTTPFailure
			if !errors.Is(err, tc.sentinel) || !errors.As(err, &failure) || failure.Operation != "discovery_interpret" || failure.Category != tc.category || failure.Status != tc.status || !strings.Contains(diagnostics.Location(err), "internal/discovery/worker.go:") {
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
