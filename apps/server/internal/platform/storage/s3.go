package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type ObjectInfo struct {
	Size        int64
	ContentType string
	ETag        string
	Prefix      []byte
}

type Client struct {
	client            *s3.Client
	publicPresigner   *s3.PresignClient
	internalPresigner *s3.PresignClient
	bucket            string
	lifetime          time.Duration
}

func New(endpoint, publicEndpoint, region, bucket, accessKeyID, secretAccessKey string, pathStyle bool, lifetime time.Duration) *Client {
	credentials := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKeyID, SecretAccessKey: secretAccessKey}, nil
	})
	client := s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String(endpoint), UsePathStyle: pathStyle, Credentials: credentials,
	})
	publicClient := s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String(publicEndpoint), UsePathStyle: pathStyle, Credentials: credentials,
	})
	return &Client{
		client: client, publicPresigner: s3.NewPresignClient(publicClient),
		internalPresigner: s3.NewPresignClient(client), bucket: bucket, lifetime: lifetime,
	}
}

func (c *Client) PresignPut(ctx context.Context, key, contentType string) (string, time.Time, error) {
	return c.presignPut(ctx, c.publicPresigner, key, contentType)
}

func (c *Client) PresignInternalPut(ctx context.Context, key, contentType string) (string, time.Time, error) {
	return c.presignPut(ctx, c.internalPresigner, key, contentType)
}

func (c *Client) presignPut(ctx context.Context, presigner *s3.PresignClient, key, contentType string) (string, time.Time, error) {
	expiresAt := time.Now().Add(c.lifetime)
	request, err := presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(key), ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(c.lifetime))
	if err != nil {
		return "", time.Time{}, &OperationError{Operation: "presign_put", Err: diagnostics.At(err)}
	}
	return request.URL, expiresAt, nil
}

func (c *Client) PresignGet(ctx context.Context, key string) (string, time.Time, error) {
	return c.presignGet(ctx, c.publicPresigner, key)
}

func (c *Client) PresignInternalGet(ctx context.Context, key string) (string, time.Time, error) {
	return c.presignGet(ctx, c.internalPresigner, key)
}

func (c *Client) presignGet(ctx context.Context, presigner *s3.PresignClient, key string) (string, time.Time, error) {
	expiresAt := time.Now().Add(c.lifetime)
	request, err := presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(key),
	}, s3.WithPresignExpires(c.lifetime))
	if err != nil {
		return "", time.Time{}, diagnostics.At(fmt.Errorf("presign get object: %w", err))
	}
	return request.URL, expiresAt, nil
}

func (c *Client) Inspect(ctx context.Context, key string, prefixBytes int64) (ObjectInfo, error) {
	head, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(key)})
	if err != nil {
		return ObjectInfo{}, &OperationError{Operation: "head_object", Err: diagnostics.At(err)}
	}
	object, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(key), Range: aws.String(fmt.Sprintf("bytes=0-%d", prefixBytes-1)),
	})
	if err != nil {
		return ObjectInfo{}, &OperationError{Operation: "get_object", Err: diagnostics.At(err)}
	}
	defer object.Body.Close()
	prefix, err := io.ReadAll(io.LimitReader(object.Body, prefixBytes))
	if err != nil {
		return ObjectInfo{}, &OperationError{Operation: "read_object_prefix", Err: diagnostics.At(err)}
	}
	return ObjectInfo{
		Size: aws.ToInt64(head.ContentLength), ContentType: aws.ToString(head.ContentType),
		ETag: aws.ToString(head.ETag), Prefix: prefix,
	}, nil
}

func (c *Client) Exists(ctx context.Context, key string) error {
	_, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(key)})
	if err == nil {
		return nil
	}
	headErr := &OperationError{Operation: "head_object", Err: diagnostics.At(err)}
	details := ObjectFailureDetails(headErr)
	if details.Code != "NotFound" || details.Status != 404 {
		return headErr
	}
	// The SDK may synthesize NotFound from any HEAD 404. Confirm with a
	// one-byte GET: only an explicit NoSuchKey can prove absence.
	object, getErr := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(key), Range: aws.String("bytes=0-0"),
	})
	if getErr != nil {
		return &OperationError{Operation: "get_object", Err: diagnostics.At(getErr)}
	}
	_ = object.Body.Close()
	return nil
}
