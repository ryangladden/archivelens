package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var originHost = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

// BucketInitializer is deliberately separate from the serving S3 client:
// only the one-shot init process receives bucket-administrator credentials.
type BucketInitializer interface {
	HeadBucket(context.Context, *s3.HeadBucketInput, ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
	CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
	PutBucketCors(context.Context, *s3.PutBucketCorsInput, ...func(*s3.Options)) (*s3.PutBucketCorsOutput, error)
}

func NewBucketInitializer(endpoint, region, key, secret string) BucketInitializer {
	return s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: key, SecretAccessKey: secret}, nil
		}),
	})
}

// InitializeBucket replaces CORS on a dedicated bucket with the exact origin.
// It never treats access denied or a transport failure as a missing bucket.
func InitializeBucket(ctx context.Context, client BucketInitializer, bucket, origin string) error {
	if bucket == "" || !validOrigin(origin) {
		return fmt.Errorf("invalid bucket name or APP_ORIGIN")
	}
	_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		if !bucketAbsent(err) {
			return fmt.Errorf("bucket inspection failed: %w", err)
		}
		if _, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
			var api smithy.APIError
			if !errors.As(err, &api) || api.ErrorCode() != "BucketAlreadyOwnedByYou" {
				return fmt.Errorf("bucket creation failed: %w", err)
			}
			if _, err = client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
				return fmt.Errorf("bucket ownership verification failed: %w", err)
			}
		}
	}
	_, err = client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(bucket), CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedOrigins: []string{origin}, AllowedMethods: []string{"GET", "HEAD", "PUT"},
			AllowedHeaders: []string{"*"}, ExposeHeaders: []string{"ETag", "Accept-Ranges", "Content-Range", "Content-Length", "Content-Encoding"},
			MaxAgeSeconds: aws.Int32(3600),
		}}},
	})
	if err != nil {
		return fmt.Errorf("bucket CORS update failed: %w", err)
	}
	return nil
}

func validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Host != "" &&
		originHost.MatchString(u.Hostname()) && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.Opaque == "" &&
		u.String() == origin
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
