package documents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/smithy-go"
	"github.com/google/uuid"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type inspectionFailureStorage struct{ failure error }

func (s inspectionFailureStorage) Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error) {
	return platformstorage.ObjectInfo{}, s.failure
}
func (s inspectionFailureStorage) PresignPut(context.Context, string, string) (string, time.Time, error) {
	panic("unexpected presign")
}
func (s inspectionFailureStorage) PresignGet(context.Context, string) (string, time.Time, error) {
	panic("unexpected presign")
}

func TestMissingUploadRetainsBothInputClassificationAndStorageCause(t *testing.T) {
	sdk := &smithy.GenericAPIError{Code: "NotFound", Message: "secret upstream message"}
	cause := &platformstorage.OperationError{Operation: "head_object", Err: sdk}
	store := &paginationStore{document: Document{UploadState: "pending"}, canEdit: true, originalArtifacts: []Artifact{{ObjectKey: "secret-object-key", Filename: "private.png"}}}
	service := NewService(store, inspectionFailureStorage{failure: cause}, nil, 1<<20)
	job, err := service.CompleteUpload(context.Background(), uuid.New(), uuid.New())
	if job.ID != uuid.Nil || !errors.Is(err, ErrInvalidUpload) || !errors.Is(err, sdk) {
		t.Fatalf("lost classification or SDK cause: %v", err)
	}
	var recovered *platformstorage.OperationError
	if !errors.As(err, &recovered) || recovered != cause {
		t.Fatal("lost typed storage cause")
	}
	if platformstorage.ObjectFailureDetails(err).Operation != "head_object" {
		t.Fatal("lost operation")
	}
}
