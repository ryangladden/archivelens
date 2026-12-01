package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestExistsConfirmsAmbiguousHead404BeforeReportingAbsence(t *testing.T) {
	for _, tc := range []struct {
		name            string
		status          int
		code, operation string
		getCalls        int
		missing         bool
	}{
		{"present", 200, "", "", 0, false},
		{"missing", 404, "NoSuchKey", "get_object", 1, true},
		{"unknown404", 404, "private-unknown", "get_object", 1, false},
		{"denied", 403, "AccessDenied", "head_object", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					getCalls++
				}
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(tc.status)
				if tc.status != 200 {
					_, _ = w.Write([]byte(`<Error><Code>` + tc.code + `</Code><Message>private object key and token</Message></Error>`))
				}
			}))
			defer server.Close()
			client := New(server.URL, server.URL, "us-east-1", "bucket", "key", "secret", true, time.Minute)
			client.client = s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(server.URL), UsePathStyle: true, RetryMaxAttempts: 1, Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
				return aws.Credentials{AccessKeyID: "key", SecretAccessKey: "secret"}, nil
			})})
			err := client.Exists(context.Background(), "private/key")
			if getCalls != tc.getCalls {
				t.Fatalf("unexpected existence probe: GET=%d", getCalls)
			}
			if tc.status == 200 {
				if err != nil {
					t.Fatal("present object rejected")
				}
				return
			}
			details := ObjectFailureDetails(err)
			var api smithy.APIError
			// An SDK-synthesized NotFound remains ambiguous to callers; only an explicit
			// NoSuchKey from the GET can be used as proof by the artifact service.
			if details.Operation != tc.operation || details.Status != tc.status || (details.Code == "NoSuchKey") != tc.missing || !errors.As(err, &api) || !strings.Contains(diagnostics.Location(err), "storage/s3.go:") || strings.Contains(err.Error(), "private object") {
				t.Fatalf("existence classification lost: %+v", details)
			}
		})
	}
}
