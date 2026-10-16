package queue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
)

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
