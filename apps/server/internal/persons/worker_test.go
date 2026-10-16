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
