package storage

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Requires a disposable RustFS endpoint and a dedicated disposable bucket.
// The test installs a CORS fixture, then verifies startup never changes it.
func TestInitializeBucketRustFSIntegration(t *testing.T) {
	endpoint, key, secret := os.Getenv("ARCHIVELENS_TEST_RUSTFS_ENDPOINT"), os.Getenv("ARCHIVELENS_TEST_RUSTFS_KEY"), os.Getenv("ARCHIVELENS_TEST_RUSTFS_SECRET")
	if endpoint == "" || key == "" || secret == "" {
		t.Skip("requires isolated RustFS credentials")
	}
	const bucket, origin = "archivelens-go-init-integration", "https://archive.example.org:443"
	ctx := context.Background()
	client := NewBucketInitializer(endpoint, "us-east-1", key, secret)
	if err := InitializeBucket(ctx, client, bucket); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	reader := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: key, SecretAccessKey: secret}, nil
		}),
	})
	_, err := reader.PutBucketCors(ctx, &s3.PutBucketCorsInput{Bucket: aws.String(bucket), CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
		AllowedOrigins: []string{origin}, AllowedMethods: []string{"GET"}, AllowedHeaders: []string{"*"},
	}}}})
	if err != nil {
		t.Fatalf("fixture CORS setup failed: %v", err)
	}
	if err := InitializeBucket(ctx, client, bucket); err != nil {
		t.Fatalf("repeat init: %v", err)
	}
	cors, err := reader.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("CORS was removed: %v", err)
	}
	if len(cors.CORSRules) != 1 || len(cors.CORSRules[0].AllowedOrigins) != 1 || cors.CORSRules[0].AllowedOrigins[0] != origin || len(cors.CORSRules[0].AllowedMethods) != 1 || cors.CORSRules[0].AllowedMethods[0] != "GET" {
		t.Fatalf("existing CORS changed: %+v", cors.CORSRules)
	}
	denied := NewBucketInitializer(endpoint, "us-east-1", "wrongkey", "wrongsecret")
	if err := InitializeBucket(ctx, denied, bucket); err == nil {
		t.Fatal("invalid administrator credentials accepted")
	} else {
		var api smithy.APIError
		if !errors.As(err, &api) {
			t.Fatalf("missing authorization cause: %T", err)
		}
		operation, _, code := BucketInitDetails(err)
		if operation != "head_bucket" || code == "" {
			t.Fatalf("missing safe diagnosis: %s %s", operation, code)
		}
	}
}
