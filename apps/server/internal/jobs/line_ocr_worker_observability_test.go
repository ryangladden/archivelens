package jobs

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestLineOCRWorkerPreservesStatusCauseAndFirstLocation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		cause    error
		category string
		sentinel error
	}{
		{"rejected", 422, nil, "rejected", ErrInvalidArtifact},
		{"unauthorized", 401, nil, "unauthorized", ErrLineOCRUnavailable},
		{"unavailable", 503, nil, "unavailable", ErrLineOCRUnavailable},
		{"timeout", 0, context.DeadlineExceeded, "timeout", ErrLineOCRUnavailable},
		{"connection", 0, &net.OpError{Op: "dial", Err: errors.New("private socket error")}, "transport", ErrLineOCRUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := NewWorkerLineOCR("http://private-worker", "private-token")
			worker.client.Transport = lineOCRRoundTrip(func(*http.Request) (*http.Response, error) {
				if tc.cause != nil {
					return nil, tc.cause
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("private worker body"))}, nil
			})
			_, err := worker.TranscribeLine(context.Background(), "https://private-signed-source", skewedLine)
			var failure *diagnostics.WorkerHTTPFailure
			if !errors.As(err, &failure) || !errors.Is(err, tc.sentinel) || failure.Status != tc.status || failure.Category != tc.category || failure.Operation != "transcribe_line" || !strings.Contains(diagnostics.Location(err), "apps/server/internal/jobs/line_ocr_worker.go:") {
				t.Fatalf("worker error lost classification/location: %v", err)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("lost cause: %v", err)
			}
			for _, secret := range []string{"private-worker", "private-token", "private-signed-source", "private worker body", "private socket error"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("leaked %q", secret)
				}
			}
		})
	}
	worker := NewWorkerLineOCR("http://[bad", "private-token")
	_, err := worker.TranscribeLine(context.Background(), "https://private-signed-source", skewedLine)
	var failure *diagnostics.WorkerHTTPFailure
	if !errors.As(err, &failure) || !errors.Is(err, ErrLineOCRUnavailable) || !strings.Contains(diagnostics.Location(err), "line_ocr_worker.go:") {
		t.Fatalf("request construction failure lost: %v", err)
	}
}
