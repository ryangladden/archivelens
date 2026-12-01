package storage

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestInspectSDKFailureOriginsAndClassification(t *testing.T) {
	for _, tc := range []struct {
		name      string
		head, get int
		code      string
		missing   bool
		operation string
	}{
		{"missing", 404, 0, "NotFound", true, "head_object"},
		{"ambiguous access", 403, 0, "unknown", false, "head_object"},
		{"outage", 503, 0, "ServiceUnavailable", false, "head_object"},
		{"get failure", 200, 500, "InternalError", false, "get_object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				status := tc.head
				if r.Method == http.MethodGet {
					status = tc.get
				}
				if status == 200 {
					w.Header().Set("Content-Length", "6")
					w.Header().Set("Content-Type", "image/png")
					return
				}
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`<Error><Code>` + tc.code + `</Code><Message>secret-signed-url private file name</Message></Error>`))
			}))
			defer server.Close()
			client := New(server.URL, server.URL, "us-east-1", "bucket", "key", "secret", true, time.Minute)
			client.client = s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(server.URL), UsePathStyle: true, RetryMaxAttempts: 1, Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
				return aws.Credentials{AccessKeyID: "key", SecretAccessKey: "secret"}, nil
			})})
			_, err := client.Inspect(context.Background(), "secret-object-key", 512)
			if err == nil {
				t.Fatal("expected failure")
			}
			details := ObjectFailureDetails(err)
			if details.Operation != tc.operation || details.Missing != tc.missing || details.Code != tc.code || details.Status != func() int {
				if tc.get != 0 && tc.head == 200 {
					return tc.get
				}
				return tc.head
			}() {
				t.Fatalf("details: %+v", details)
			}
			origin := diagnostics.Location(err)
			if !strings.Contains(origin, "storage/s3.go:") || !strings.Contains(origin, "storage.(*Client).Inspect") {
				t.Fatalf("not SDK call boundary: %s", origin)
			}
			var api smithy.APIError
			if !errors.As(err, &api) {
				t.Fatal("lost SDK cause")
			}
			if strings.Contains(err.Error(), "secret-signed-url") || strings.Contains(err.Error(), "secret-object-key") {
				t.Fatalf("unsafe wrapper: %s", err.Error())
			}
		})
	}
}

func TestContradictoryS3ResponsesNeverProveAbsence(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{403, "NoSuchKey"}, {500, "NoSuchKey"}, {404, "AccessDenied"}, {404, "secret-unrecognized"}} {
		failure := &OperationError{Operation: "head_object", Err: &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: tc.status}}, Err: &smithy.GenericAPIError{Code: tc.code, Message: "private response"}}}
		if got := ObjectFailureDetails(failure); got.Missing || got.Status != tc.status {
			t.Fatalf("ambiguous S3 response %+v", got)
		}
	}
}

func TestStorageTransportCategoriesAreBounded(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "timeout"},
		{&url.Error{Op: "GET private-url", URL: "private-url", Err: x509.UnknownAuthorityError{}}, "tls"},
		{&url.Error{Op: "PUT private-url", URL: "private-url", Err: errors.New("secret host")}, "network"},
		{errors.New("secret unknown transport"), "unknown"},
	} {
		got := ObjectFailureDetails(&OperationError{Operation: "head_object", Err: tc.err})
		if got.Transport != tc.want {
			t.Fatalf("transport category %q want %q", got.Transport, tc.want)
		}
	}
}

func TestPresignPutSDKFailurePreservesOriginAndCause(t *testing.T) {
	failure := errors.New("secret credential from provider")
	sdk := s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String("http://localhost"), UsePathStyle: true, Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return aws.Credentials{}, failure })})
	client := &Client{bucket: "bucket", lifetime: time.Minute, publicPresigner: s3.NewPresignClient(sdk)}
	_, _, err := client.PresignPut(context.Background(), "private/key", "image/png")
	if !errors.Is(err, failure) || ObjectFailureDetails(err).Operation != "presign_put" || !strings.Contains(diagnostics.Location(err), "storage.(*Client).presignPut") {
		t.Fatalf("presign cause/origin: %s %+v", diagnostics.Location(err), ObjectFailureDetails(err))
	}
	if strings.Contains(err.Error(), "secret credential") {
		t.Fatal("wrapper exposed dependency text")
	}
}
