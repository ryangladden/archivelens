package storage

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

type fakeBucket struct {
	headErr, createErr, corsErr error
	raceOwned                   bool
	heads, creates, corsCalls   int
	cors                        *s3.PutBucketCorsInput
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
func (f *fakeBucket) PutBucketCors(_ context.Context, input *s3.PutBucketCorsInput, _ ...func(*s3.Options)) (*s3.PutBucketCorsOutput, error) {
	f.corsCalls++
	f.cors = input
	if f.corsErr != nil {
		return nil, f.corsErr
	}
	return &s3.PutBucketCorsOutput{}, nil
}
func apiError(code string) error {
	return &smithy.GenericAPIError{Code: code, Message: "private upstream body"}
}

func TestInitializeBucketExistingAndAbsent(t *testing.T) {
	for _, test := range []struct {
		name    string
		headErr error
		creates int
	}{
		{"existing", nil, 0},
		{"absent", apiError("NotFound"), 1},
		{"http404", &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 404}}}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := &fakeBucket{headErr: test.headErr}
			if err := InitializeBucket(context.Background(), f, "dedicated", "https://archive.example.org:443"); err != nil {
				t.Fatal(err)
			}
			if f.creates != test.creates || f.corsCalls != 1 {
				t.Fatalf("unexpected operations: %+v", f)
			}
			rules := f.cors.CORSConfiguration.CORSRules
			if len(rules) != 1 || len(rules[0].AllowedOrigins) != 1 || rules[0].AllowedOrigins[0] != "https://archive.example.org:443" || len(rules[0].ExposeHeaders) != 5 {
				t.Fatalf("unexpected CORS rules: %+v", rules)
			}
		})
	}
}

func TestInitializeBucketFailsClosed(t *testing.T) {
	for _, err := range []error{apiError("AccessDenied"), errors.New("network unavailable"),
		&smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 403}}},
		&smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 404}}, Err: apiError("AccessDenied")}} {
		f := &fakeBucket{headErr: err}
		if got := InitializeBucket(context.Background(), f, "dedicated", "https://archive.example.org"); !errors.Is(got, err) || f.creates != 0 || f.corsCalls != 0 {
			t.Fatalf("denial/transport was treated as missing: %v", got)
		}
	}
	for _, origin := range []string{"http://archive.example.org", "https://archive.example.org/path", "https://archive.example.org/?x=1", "https://user@archive.example.org", "https://archive.example.org<bad>", "https://archive.example.org:bad", "https://archive.example.org#fragment"} {
		f := &fakeBucket{}
		if err := InitializeBucket(context.Background(), f, "dedicated", origin); err == nil || f.heads != 0 {
			t.Errorf("accepted invalid origin %q", origin)
		}
	}
	f := &fakeBucket{corsErr: apiError("AccessDenied")}
	if err := InitializeBucket(context.Background(), f, "dedicated", "https://archive.example.org"); !errors.Is(err, f.corsErr) {
		t.Fatalf("CORS denial not propagated: %v", err)
	}
}

func TestInitializeBucketRaceOwnedByUs(t *testing.T) {
	f := &fakeBucket{headErr: apiError("NotFound"), createErr: apiError("BucketAlreadyOwnedByYou"), raceOwned: true}
	if err := InitializeBucket(context.Background(), f, "dedicated", "https://archive.example.org"); err != nil || f.heads != 2 || f.corsCalls != 1 {
		t.Fatalf("failed to recheck ownership: %v", err)
	}
}
