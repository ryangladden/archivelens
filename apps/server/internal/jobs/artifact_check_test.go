package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type artifactCompletionStore struct {
	*jobTestStore
	completes int
}

func (s *artifactCompletionStore) CompleteArtifactJob(ctx context.Context, job, attempt uuid.UUID) (QueuedJob, error) {
	s.completes++
	return s.jobTestStore.CompleteArtifactJob(ctx, job, attempt)
}

type artifactCheckStorage struct {
	*jobTestStorage
	failure error
	key     string
	calls   int
}

func (s *artifactCheckStorage) Exists(_ context.Context, key string) error {
	s.calls++
	if s.key == key {
		return s.failure
	}
	return nil
}
func artifactCheckError(status int, code string) error {
	return &platformstorage.OperationError{Operation: "head_object", Err: diagnostics.At(&smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}},
		Err:      &smithy.GenericAPIError{Code: code, Message: "secret storage URL key body"},
	})}
}
func TestRequiredArtifactChecksNeverPromoteUncertainAbsence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cause   error
		missing bool
	}{
		{"recognized", artifactCheckError(404, "NoSuchKey"), true},
		{"unknown404", artifactCheckError(404, "private-unknown-code"), false},
		{"sdk-notfound", artifactCheckError(404, "NotFound"), false},
		{"forbidden", artifactCheckError(403, "AccessDenied"), false},
		{"timeout", &platformstorage.OperationError{Operation: "head_object", Err: diagnostics.At(context.DeadlineExceeded)}, false},
		{"success", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, job, attempt := uuid.New(), uuid.New(), uuid.New()
			next := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: doc, JobType: "transcription"}
			store := &artifactCompletionStore{jobTestStore: &jobTestStore{documentID: doc, queued: next, required: map[string]string{"thumbnail:1": "secret-thumb", "preview:1": "preview", "transcription_source:1": "source"}}}
			storage := &artifactCheckStorage{jobTestStorage: &jobTestStorage{}, key: "secret-thumb", failure: tc.cause}
			queue := &jobTestQueue{}
			service := NewService(store, storage, queue)
			got, err := service.CompleteArtifactJob(context.Background(), doc, job, attempt)
			if tc.cause == nil {
				if err != nil || got != next || queue.enqueued != next || storage.calls != 3 || store.completes != 1 {
					t.Fatalf("completion changed: %v %#v", err, got)
				}
				return
			}
			var failure *RequiredArtifactCheckFailure
			if !errors.As(err, &failure) || !errors.Is(err, tc.cause) || errors.Is(err, ErrInvalidArtifact) != tc.missing || failure.Missing != tc.missing || failure.Kind != "thumbnail" || got != (QueuedJob{}) || queue.enqueued != (QueuedJob{}) || store.completes != 0 {
				t.Fatalf("classification/dispatch changed: %T %+v %v", err, failure, err)
			}
			if strings.Contains(fmt.Sprint(err), "secret") || !strings.Contains(diagnostics.Location(err), "artifact_check_test.go:") {
				t.Fatal("error leaked details or lost origin")
			}
		})
	}
}
