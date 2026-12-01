package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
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
			Queues:       map[string]int{"artifacts": 1, "transcription": 1, "normalization": 1, "segmentation": 1, "classification": 1, "embedding": 1},
			ErrorHandler: asynq.ErrorHandlerFunc(logDispatchError),
		}),
		workerURL: strings.TrimRight(workerURL, "/"),
		token:     token,
		client:    &http.Client{Timeout: 2 * time.Minute},
	}
}

func logDispatchError(ctx context.Context, task *asynq.Task, cause error) {
	event := log.Error().Str("event", "operational_failure").Str("operation", "dispatch_worker").
		Str("code", "worker_dispatch_failed").Str("dispatch_state", "worker_delivery_failed").
		Bool("retryable", !errors.Is(cause, asynq.SkipRetry)).
		Str("cause_origin", diagnostics.Location(cause)).
		Str("cause_type", diagnostics.CauseType(cause))
	if taskID, ok := asynq.GetTaskID(ctx); ok {
		if parsed, err := uuid.Parse(taskID); err == nil {
			event = event.Str("task_id", parsed.String())
		}
	}
	switch task.Type() {
	case ArtifactJobType, TranscriptionJobType, NormalizationJobType, SegmentationJobType, ClassificationJobType, EmbeddingJobType:
		event = event.Str("task_type", task.Type())
	default:
		event = event.Str("task_type", "unknown")
	}
	var identifiers struct {
		JobID      uuid.UUID `json:"job_id"`
		AttemptID  uuid.UUID `json:"attempt_id"`
		DocumentID uuid.UUID `json:"document_id"`
	}
	if err := json.Unmarshal(task.Payload(), &identifiers); err == nil {
		if identifiers.JobID != uuid.Nil {
			event = event.Str("job_id", identifiers.JobID.String())
		}
		if identifiers.AttemptID != uuid.Nil {
			event = event.Str("attempt_id", identifiers.AttemptID.String())
		}
		if identifiers.DocumentID != uuid.Nil {
			event = event.Str("document_id", identifiers.DocumentID.String())
		}
	}
	if status, category := workerHTTPDetails(cause); status != 0 {
		event = event.Int("worker_http_status", status).Str("transport_category", category)
	} else if category != "unknown" {
		event = event.Str("transport_category", category)
	}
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
	mux.HandleFunc(ClassificationJobType, d.dispatchClassification)
	mux.HandleFunc(EmbeddingJobType, d.dispatchEmbedding)
	return diagnostics.At(d.server.Start(mux))
}

func (d *Dispatcher) dispatchNormalization(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/normalization", "normalization")
}

func (d *Dispatcher) dispatchSegmentation(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/segmentation", "segmentation")
}

func (d *Dispatcher) dispatchClassification(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/classification", "classification")
}

func (d *Dispatcher) dispatchEmbedding(ctx context.Context, task *asynq.Task) error {
	return d.dispatchProcessing(ctx, task, "/v1/jobs/embedding", "embedding")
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
		return &WorkerHTTPError{Err: diagnostics.At(err)}
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/json")
	response, err := d.client.Do(req)
	if err != nil {
		return &WorkerHTTPError{Err: diagnostics.At(err)}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusAccepted {
		return nil
	}
	if response.StatusCode == http.StatusConflict || response.StatusCode == http.StatusUnprocessableEntity {
		return &WorkerHTTPError{Status: response.StatusCode, Err: diagnostics.At(asynq.SkipRetry)}
	}
	return &WorkerHTTPError{Status: response.StatusCode, Err: diagnostics.At(errors.New("worker dispatch rejected"))}
}
