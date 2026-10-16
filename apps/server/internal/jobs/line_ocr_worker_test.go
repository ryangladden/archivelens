package jobs

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type lineOCRRoundTrip func(*http.Request) (*http.Response, error)

func (roundTrip lineOCRRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestWorkerLineOCRUsesServiceAuthenticationAndReturnsText(t *testing.T) {
	worker := NewWorkerLineOCR("http://worker", "secret-token")
	worker.client.Transport = lineOCRRoundTrip(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/transcribe/line" || request.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatal("line OCR request was not sent to the authenticated worker endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"text":"Dear Ada"}`))}, nil
	})
	text, err := worker.TranscribeLine(context.Background(), "http://storage/source.png", skewedLine)
	if err != nil || text != "Dear Ada" {
		t.Fatalf("unexpected OCR result: %q, %v", text, err)
	}
}

func TestWorkerLineOCRClassifiesInvalidSelectionAndOutage(t *testing.T) {
	for _, scenario := range []struct {
		status int
		want   error
	}{
		{http.StatusUnprocessableEntity, ErrInvalidArtifact},
		{http.StatusServiceUnavailable, ErrLineOCRUnavailable},
	} {
		worker := NewWorkerLineOCR("http://worker", "secret-token")
		worker.client.Transport = lineOCRRoundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: scenario.status, Body: io.NopCloser(strings.NewReader("private source text"))}, nil
		})
		_, err := worker.TranscribeLine(context.Background(), "http://storage/source.png", skewedLine)
		if !errors.Is(err, scenario.want) || strings.Contains(err.Error(), "private source text") {
			t.Fatalf("worker failure leaked response or was misclassified: %v", err)
		}
	}
}
