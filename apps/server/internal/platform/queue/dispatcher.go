package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type Dispatcher struct {
	server    *asynq.Server
	workerURL string
	token     string
	client    *http.Client
}

func NewDispatcher(address, workerURL, token string) *Dispatcher {
	return &Dispatcher{
		server: asynq.NewServer(asynq.RedisClientOpt{Addr: address}, asynq.Config{
			Concurrency:  4,
			Queues:       map[string]int{"artifacts": 1, "transcription": 1, "normalization": 1, "segmentation": 1},
			ErrorHandler: asynq.ErrorHandlerFunc(logDispatchError),
		}),
		workerURL: strings.TrimRight(workerURL, "/"),
		token:     token,
		client:    &http.Client{Timeout: 2 * time.Minute},
	}
}

func logDispatchError(ctx context.Context, task *asynq.Task, cause error) {
	taskID, _ := asynq.GetTaskID(ctx)
	event := log.Error().
		Str("task_id", taskID).
		Str("task_type", task.Type()).
		Str("cause_origin", diagnostics.Location(cause)).
		Str("error_type", fmt.Sprintf("%T", cause))
	if retryCount, ok := asynq.GetRetryCount(ctx); ok {
		event = event.Int("retry_count", retryCount)
	}
	event.Msg("worker dispatch failed")
}

func (d *Dispatcher) Start() error {
	mux := asynq.NewServeMux()
	mux.HandleFunc(ArtifactJobType, d.dispatchArtifacts)
	mux.HandleFunc(TranscriptionJobType, d.dispatchTranscription)
	mux.HandleFunc(NormalizationJobType, d.dispatchNormalization)
	mux.HandleFunc(SegmentationJobType, d.dispatchSegmentation)
	return diagnostics.At(d.server.Start(mux))
}

func (d *Dispatcher) dispatchNormalization(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/normalization", "normalization")
}

func (d *Dispatcher) dispatchSegmentation(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/segmentation", "segmentation")
}

func (d *Dispatcher) dispatchProcessing(ctx context.Context, task *asynq.Task, endpoint, name string) error {
	var payload jobs.QueuedJob
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return diagnostics.At(fmt.Errorf("decode %s job: %w: %w", name, asynq.SkipRetry, err))
	}
	return d.dispatch(ctx, endpoint, payload, name)
}

func (d *Dispatcher) dispatchTranscription(ctx context.Context, task *asynq.Task) error {
	var payload jobs.QueuedJob
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return diagnostics.At(fmt.Errorf("decode transcription job: %w: %w", asynq.SkipRetry, err))
	}
	return d.dispatch(ctx, "/v1/jobs/transcription", payload, "transcription")
}

func (d *Dispatcher) Shutdown() { d.server.Shutdown() }

func (d *Dispatcher) dispatchArtifacts(ctx context.Context, task *asynq.Task) error {
	var payload ArtifactJob
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return diagnostics.At(fmt.Errorf("decode artifact job: %w: %w", asynq.SkipRetry, err))
	}
	return d.dispatch(ctx, "/v1/jobs/artifacts", payload, "artifact")
}

func (d *Dispatcher) dispatch(ctx context.Context, endpoint string, payload any, name string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return diagnostics.At(fmt.Errorf("encode worker request: %w", err))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.workerURL+endpoint, bytes.NewReader(body))
	if err != nil {
		return diagnostics.At(err)
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/json")
	response, err := d.client.Do(req)
	if err != nil {
		return diagnostics.At(fmt.Errorf("dispatch %s job: %w", name, err))
	}
	defer response.Body.Close()
	message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	if response.StatusCode == http.StatusAccepted {
		return nil
	}
	if response.StatusCode == http.StatusConflict || response.StatusCode == http.StatusUnprocessableEntity {
		return diagnostics.At(fmt.Errorf("worker rejected %s job (%d): %s: %w", name, response.StatusCode, strings.TrimSpace(string(message)), asynq.SkipRetry))
	}
	return diagnostics.At(fmt.Errorf("worker %s dispatch failed (%d): %s", name, response.StatusCode, strings.TrimSpace(string(message))))
}
