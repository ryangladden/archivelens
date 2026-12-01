package storage

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// Only the server's startup path uses bucket-administrator credentials.
// CORS is operator-managed while its initialization is disabled.
type BucketInitializer interface {
	HeadBucket(context.Context, *s3.HeadBucketInput, ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
	CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
}

type BucketInitError struct {
	Operation string // One of the fixed operation names below; never a dependency message.
	Err       error
}

func (e *BucketInitError) Error() string { return "bucket " + e.Operation + " failed" }
func (e *BucketInitError) Unwrap() error { return e.Err }

func bucketFailure(operation string, err error) error {
	return diagnostics.At(&BucketInitError{Operation: operation, Err: err})
}

// BucketInitDetails returns only a fixed operation, an HTTP status, and a
// recognized S3 error code. Never log an untrusted upstream message or URL.
func BucketInitDetails(err error) (operation string, status int, code string) {
	var initErr *BucketInitError
	if errors.As(err, &initErr) {
		operation = initErr.Operation
	}
	var response *smithyhttp.ResponseError
	if errors.As(err, &response) && response.Response != nil && response.HTTPStatusCode() >= 100 && response.HTTPStatusCode() <= 599 {
		status = response.HTTPStatusCode()
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "NotFound", "NoSuchBucket",
			"BucketAlreadyOwnedByYou", "InvalidBucketName", "AuthorizationHeaderMalformed",
			"RequestTimeTooSkewed", "PermanentRedirect", "InvalidRequest", "NotImplemented", "AllAccessDisabled":
			code = api.ErrorCode()
		default:
			code = "unrecognized"
		}
	}
	return operation, status, code
}

func NewBucketInitializer(endpoint, region, key, secret string) BucketInitializer {
	return s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: key, SecretAccessKey: secret}, nil
		}),
	})
}

// InitializeBucket checks and creates a missing bucket. It does not read or
// write CORS. The operator's existing policy is left untouched while testing.
func InitializeBucket(ctx context.Context, client BucketInitializer, bucket string) error {
	if bucket == "" {
		return bucketFailure("validate_bucket", errors.New("bucket is required"))
	}
	_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		if !bucketAbsent(err) {
			return bucketFailure("head_bucket", diagnostics.At(err))
		}
		if _, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
			var api smithy.APIError
			if !errors.As(err, &api) || api.ErrorCode() != "BucketAlreadyOwnedByYou" {
				return bucketFailure("create_bucket", diagnostics.At(err))
			}
			if _, err = client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
				return bucketFailure("verify_bucket", diagnostics.At(err))
			}
		}
	}
	// Temporary test release: do not PutBucketCors. Retain the operator's
	// existing CORS policy; revisit after the bucket/signature issue is resolved.
	return nil
}

func bucketAbsent(err error) bool {
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "NoSuchBucket", "NotFound":
			return true
		case "": // Some S3-compatible HeadBucket responses omit an error code.
		default:
			return false
		}
	}
	var response *smithyhttp.ResponseError
	return errors.As(err, &response) && response.HTTPStatusCode() == 404
}
