package persons

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestWorkerValidatorAuthenticatesAndAcceptsCanonicalPortrait(t *testing.T) {
	validator := NewWorkerValidator("http://worker", "secret")
	validator.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("missing worker authentication")
		}
		if request.URL.Path != "/v1/validate/person-portrait" {
			t.Errorf("unexpected path %q", request.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})

	if err := validator.Validate(context.Background(), "http://storage/portrait", 512); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerValidatorRetainsStatusAndTransportWithoutResponseText(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		cause  error
	}{
		{"unavailable", 503, nil}, {"timeout", 0, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			validator := NewWorkerValidator("http://private-worker", "private-token")
			validator.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				if tc.cause != nil {
					return nil, tc.cause
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("private worker body"))}, nil
			})
			err := validator.Validate(context.Background(), "https://private-signed-url", 48)
			var failure *ValidatorCallError
			if !errors.As(err, &failure) || failure.Status != tc.status || tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("lost worker status or cause: %v", err)
			}
			for _, secret := range []string{"private-worker", "private-token", "private-signed-url", "private worker body"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("unsafe error: %v", err)
				}
			}
		})
	}
}

func TestWorkerValidatorMapsRejectedPortrait(t *testing.T) {
	validator := NewWorkerValidator("http://worker", "secret")
	validator.client.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnprocessableEntity, Body: io.NopCloser(strings.NewReader(""))}, nil
	})

	err := validator.Validate(context.Background(), "http://storage/portrait", 48)
	if !errors.Is(err, ErrInvalidPortrait) {
		t.Fatalf("validation error = %v, want ErrInvalidPortrait", err)
	}
}
