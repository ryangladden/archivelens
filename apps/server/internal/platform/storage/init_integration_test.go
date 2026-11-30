package storage

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// Requires a disposable RustFS endpoint and a dedicated disposable bucket.
// Never point this test at a shared/production bucket: it replaces CORS.
func TestInitializeBucketRustFSIntegration(t *testing.T) {
	endpoint, key, secret := os.Getenv("ARCHIVELENS_TEST_RUSTFS_ENDPOINT"), os.Getenv("ARCHIVELENS_TEST_RUSTFS_KEY"), os.Getenv("ARCHIVELENS_TEST_RUSTFS_SECRET")
	if endpoint == "" || key == "" || secret == "" {
		t.Skip("requires isolated RustFS credentials")
	}
	const bucket, origin = "archivelens-go-init-integration", "https://archive.example.org:443"
	ctx := context.Background()
	client := NewBucketInitializer(endpoint, "us-east-1", key, secret)
	for i := 0; i < 2; i++ {
		if err := InitializeBucket(ctx, client, bucket, origin); err != nil {
			t.Fatalf("init iteration %d: %v", i, err)
		}
	}
	reader := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: key, SecretAccessKey: secret}, nil
		}),
	})
	cors, err := reader.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("CORS was not persisted: %v", err)
	}
	if len(cors.CORSRules) != 1 || len(cors.CORSRules[0].AllowedOrigins) != 1 || cors.CORSRules[0].AllowedOrigins[0] != origin {
		t.Fatalf("unexpected stored origin: %+v", cors.CORSRules)
	}
	denied := NewBucketInitializer(endpoint, "us-east-1", "wrongkey", "wrongsecret")
	if err := InitializeBucket(ctx, denied, bucket, origin); err == nil {
		t.Fatal("invalid administrator credentials accepted")
	} else {
		var api smithy.APIError
		if !errors.As(err, &api) {
			t.Fatalf("missing upstream authorization cause: %T", err)
		}
	}
}
