package storage

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type fakeBucket struct {
	headErr, createErr        error
	raceOwned                 bool
	heads, creates, corsCalls int
}

func (f *fakeBucket) HeadBucket(context.Context, *s3.HeadBucketInput, ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	f.heads++
	if f.headErr != nil && !(f.raceOwned && f.heads > 1) {
		return nil, f.headErr
	}
	return &s3.HeadBucketOutput{}, nil
}
func (f *fakeBucket) CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error) {
	f.creates++
	if f.createErr != nil {
		return nil, f.createErr
	}
	return &s3.CreateBucketOutput{}, nil
}

// This is deliberately outside BucketInitializer: any future accidental CORS
// call will need an explicit interface change and an updated regression test.
func (f *fakeBucket) PutBucketCors(context.Context, *s3.PutBucketCorsInput, ...func(*s3.Options)) (*s3.PutBucketCorsOutput, error) {
	f.corsCalls++
	return &s3.PutBucketCorsOutput{}, nil
}
func apiError(code string) error {
	return &smithy.GenericAPIError{Code: code, Message: "private upstream body with secret"}
}

func TestInitializeBucketLeavesCORSUntouched(t *testing.T) {
	for _, tc := range []struct {
		name    string
		headErr error
		creates int
	}{
		{"existing", nil, 0},
		{"absent", apiError("NotFound"), 1},
		{"http404", &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 404}}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBucket{headErr: tc.headErr}
			if err := InitializeBucket(context.Background(), f, "dedicated"); err != nil {
				t.Fatal(err)
			}
			if f.creates != tc.creates || f.corsCalls != 0 {
				t.Fatalf("unexpected bucket/CORS calls: %+v", f)
			}
		})
	}
}

func TestBucketInitFailuresHaveSafeOperationAndCode(t *testing.T) {
	for _, tc := range []struct {
		name        string
		client      fakeBucket
		stage, code string
		status      int
	}{
		{"head denied", fakeBucket{headErr: apiError("AccessDenied")}, "head_bucket", "AccessDenied", 0},
		{"create bad key", fakeBucket{headErr: apiError("NotFound"), createErr: apiError("InvalidAccessKeyId")}, "create_bucket", "InvalidAccessKeyId", 0},
		{"head HTTP403", fakeBucket{headErr: &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 403}}, Err: apiError("SignatureDoesNotMatch")}}, "head_bucket", "SignatureDoesNotMatch", 403},
		{"head masked 404", fakeBucket{headErr: &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 404}}, Err: apiError("AccessDenied")}}, "head_bucket", "AccessDenied", 404},
		{"unknown error", fakeBucket{headErr: apiError("SensitiveUserProvidedCode")}, "head_bucket", "unrecognized", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &tc.client
			err := InitializeBucket(context.Background(), f, "dedicated")
			if err == nil || f.corsCalls != 0 {
				t.Fatalf("accepted dependency failure: %v", err)
			}
			operation, status, code := BucketInitDetails(err)
			if operation != tc.stage || status != tc.status || code != tc.code {
				t.Fatalf("unexpected safe details: %q %d %q", operation, status, code)
			}
			if !strings.Contains(diagnostics.Location(err), "storage/init.go") || !strings.Contains(diagnostics.Location(err), "storage.InitializeBucket") || strings.Contains(diagnostics.Location(err), "bucketFailure") || strings.Contains(err.Error(), "private upstream body") {
				t.Fatalf("missing origin or leaked error body: %v", err)
			}
			if !errors.Is(err, f.headErr) && !errors.Is(err, f.createErr) {
				t.Fatal("underlying cause lost")
			}
		})
	}
	f := &fakeBucket{}
	if err := InitializeBucket(context.Background(), f, ""); err == nil || f.heads != 0 {
		t.Fatalf("accepted missing bucket: %v", err)
	}
}

func TestInitializeBucketRaceOwnedByUs(t *testing.T) {
	f := &fakeBucket{headErr: apiError("NotFound"), createErr: apiError("BucketAlreadyOwnedByYou"), raceOwned: true}
	if err := InitializeBucket(context.Background(), f, "dedicated"); err != nil || f.heads != 2 || f.corsCalls != 0 {
		t.Fatalf("failed ownership recheck: %v", err)
	}
	f.raceOwned = false
	f.heads = 0
	if err := InitializeBucket(context.Background(), f, "dedicated"); err == nil {
		t.Fatal("accepted failed ownership recheck")
	} else {
		operation, _, _ := BucketInitDetails(err)
		if operation != "verify_bucket" {
			t.Fatalf("wrong stage %q", operation)
		}
	}
}
