package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestDispatchFailureLogsSourceWithoutTaskPayloadOrErrorText(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	logDispatchError(context.Background(), asynq.NewTask(ArtifactJobType, []byte("private task payload")), diagnostics.At(errors.New("private worker detail")))
	for _, wanted := range []string{ArtifactJobType, "cause_origin", "dispatcher_test.go", `"event":"operational_failure"`, `"operation":"dispatch_worker"`, `"retryable":true`} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("missing %q from dispatch failure log: %s", wanted, logs.String())
		}
	}
	for _, secret := range []string{"private task payload", "private worker detail"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("dispatch failure log exposed %q: %s", secret, logs.String())
		}
	}
}

func TestDispatchFailureLogsDurableIdentifiers(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	jobID, attemptID, documentID := uuid.New(), uuid.New(), uuid.New()
	payload, err := json.Marshal(ArtifactJob{JobID: jobID, AttemptID: attemptID, DocumentID: documentID})
	if err != nil {
		t.Fatal(err)
	}
	logDispatchError(context.Background(), asynq.NewTask(ArtifactJobType, payload), diagnostics.At(errors.New("private worker detail")))
	for _, wanted := range []string{jobID.String(), attemptID.String(), documentID.String()} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("missing durable identifier %q from dispatch failure log: %s", wanted, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private worker detail") {
		t.Fatalf("dispatch failure log exposed worker detail: %s", logs.String())
	}
}

func TestWorkerDispatchFailureDoesNotLogUntrustedTaskType(t *testing.T) {
	var logs bytes.Buffer
	prior := log.Logger
	log.Logger = zerolog.New(&logs).Level(zerolog.ErrorLevel)
	t.Cleanup(func() { log.Logger = prior })
	logDispatchError(context.Background(), asynq.NewTask("private-token-in-type", []byte("private payload")), errors.Join(asynq.SkipRetry, errors.New("secret worker response")))
	if strings.Count(logs.String(), `"event":"operational_failure"`) != 1 || !strings.Contains(logs.String(), `"task_type":"unknown"`) || !strings.Contains(logs.String(), `"retryable":false`) {
		t.Fatalf("unsafe dispatch classification: %s", logs.String())
	}
	for _, secret := range []string{"private-token-in-type", "private payload", "secret worker response"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("leaked %q", secret)
		}
	}
}

func TestWorkerResponseBodyDoesNotEnterQueueFailure(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte("private signed URL"))
	}))
	t.Cleanup(worker.Close)
	dispatcher := &Dispatcher{workerURL: worker.URL, client: worker.Client()}
	err := dispatcher.dispatch(context.Background(), "/v1/jobs/artifacts", map[string]string{"job_id": "test"}, "artifact")
	if !errors.Is(err, asynq.SkipRetry) || !strings.Contains(err.Error(), "422") {
		t.Fatalf("worker rejection was not classified safely: %v", err)
	}
	if strings.Contains(err.Error(), "private signed URL") {
		t.Fatalf("worker response leaked into queue error: %v", err)
	}
}

func TestMalformedTasksPreserveSkipRetryAndDecodeCause(t *testing.T) {
	tests := []struct {
		name string
		call func(*Dispatcher, context.Context, *asynq.Task) error
	}{
		{name: "artifact", call: (*Dispatcher).dispatchArtifacts},
		{name: "transcription", call: (*Dispatcher).dispatchTranscription},
		{name: "normalization", call: func(d *Dispatcher, ctx context.Context, task *asynq.Task) error {
			return d.dispatchNormalization(ctx, task)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.call(&Dispatcher{}, context.Background(), asynq.NewTask("test", []byte("{")))
			if !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("error = %v, want asynq.SkipRetry", err)
			}
			var syntaxErr *json.SyntaxError
			if !errors.As(err, &syntaxErr) {
				t.Fatalf("error = %v, want JSON syntax cause", err)
			}
		})
	}
}
