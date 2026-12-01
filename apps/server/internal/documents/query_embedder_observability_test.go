package documents

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestQueryEmbedderPreservesBoundedWorkerHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		cause    error
		category string
	}{
		{"rejected", 422, nil, "rejected"}, {"unauthorized", 401, nil, "unauthorized"}, {"unavailable", 503, nil, "unavailable"},
		{"timeout", 0, context.DeadlineExceeded, "timeout"}, {"connection", 0, &net.OpError{Op: "dial", Err: errors.New("private connection")}, "transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := NewWorkerQueryEmbedder("http://private-worker", "private-token")
			worker.client.Transport = queryFailureTransport{status: tc.status, cause: tc.cause}
			_, err := worker.EmbedQuery(context.Background(), "secret search text")
			var failure *diagnostics.WorkerHTTPFailure
			if !errors.As(err, &failure) || failure.Operation != "embed_query" || failure.Status != tc.status || failure.Category != tc.category || !strings.Contains(diagnostics.Location(err), "apps/server/internal/documents/query_embedder.go:") {
				t.Fatalf("worker failure metadata lost: %v", err)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("worker transport cause lost: %v", err)
			}
			for _, secret := range []string{"private-worker", "private-token", "secret search text", "private connection", "secret worker body"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("unsafe error: %v", err)
				}
			}
		})
	}
	worker := NewWorkerQueryEmbedder("http://[invalid", "private-token")
	_, err := worker.EmbedQuery(context.Background(), "secret search text")
	var failure *diagnostics.WorkerHTTPFailure
	if !errors.As(err, &failure) || !strings.Contains(diagnostics.Location(err), "query_embedder.go:") {
		t.Fatalf("request construction cause lost: %v", err)
	}
	worker = NewWorkerQueryEmbedder("http://private-worker", "private-token")
	worker.client.Timeout = 5 * time.Millisecond
	worker.client.Transport = queryFailureTransport{cause: context.DeadlineExceeded}
	_, err = worker.EmbedQuery(context.Background(), "secret search text")
	if !errors.As(err, &failure) || failure.Category != "timeout" {
		t.Fatalf("timeout lost: %v", err)
	}
}

type queryFailureTransport struct {
	status int
	cause  error
}

func (tr queryFailureTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	if tr.cause != nil {
		return nil, tr.cause
	}
	return &http.Response{StatusCode: tr.status, Body: http.NoBody}, nil
}
