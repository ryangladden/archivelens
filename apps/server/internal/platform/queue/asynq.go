package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

const (
	ArtifactJobType      = "document:artifacts"
	TranscriptionJobType = "document:transcription"
	NormalizationJobType = "document:normalization"
	SegmentationJobType  = "document:segmentation"
)

type ArtifactJob struct {
	JobID      uuid.UUID `json:"job_id"`
	AttemptID  uuid.UUID `json:"attempt_id"`
	DocumentID uuid.UUID `json:"document_id"`
}

type Client struct {
	client *asynq.Client
}

func New(address string) *Client {
	return &Client{client: asynq.NewClient(asynq.RedisClientOpt{Addr: address})}
}

func (c *Client) Close() error { return diagnostics.At(c.client.Close()) }

func (c *Client) EnqueueArtifact(ctx context.Context, job ArtifactJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return diagnostics.At(fmt.Errorf("marshal artifact job: %w", err))
	}
	_, err = c.client.EnqueueContext(ctx, asynq.NewTask(ArtifactJobType, payload),
		asynq.MaxRetry(5), asynq.Queue("artifacts"), asynq.TaskID(job.AttemptID.String()))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	if err != nil {
		return diagnostics.At(fmt.Errorf("enqueue artifact job: %w", err))
	}
	return nil
}

func (c *Client) EnqueueTranscription(ctx context.Context, job jobs.QueuedJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return diagnostics.At(fmt.Errorf("marshal transcription job: %w", err))
	}
	_, err = c.client.EnqueueContext(ctx, asynq.NewTask(TranscriptionJobType, payload),
		asynq.MaxRetry(5), asynq.Queue("transcription"), asynq.TaskID(job.AttemptID.String()))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	if err != nil {
		return diagnostics.At(fmt.Errorf("enqueue transcription job: %w", err))
	}
	return nil
}

func (c *Client) EnqueueJob(ctx context.Context, job jobs.QueuedJob) error {
	switch job.JobType {
	case "transcription":
		return c.EnqueueTranscription(ctx, job)
	case "artifacts":
		return c.EnqueueArtifact(ctx, ArtifactJob{JobID: job.JobID, AttemptID: job.AttemptID, DocumentID: job.DocumentID})
	case "normalization":
		return c.enqueueProcessing(ctx, NormalizationJobType, "normalization", job)
	case "segmentation":
		return c.enqueueProcessing(ctx, SegmentationJobType, "segmentation", job)
	default:
		return diagnostics.At(fmt.Errorf("unsupported retry job type %q", job.JobType))
	}
}

func (c *Client) enqueueProcessing(ctx context.Context, taskType, queueName string, job jobs.QueuedJob) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return diagnostics.At(fmt.Errorf("marshal %s job: %w", queueName, err))
	}
	_, err = c.client.EnqueueContext(ctx, asynq.NewTask(taskType, payload), asynq.MaxRetry(5), asynq.Queue(queueName), asynq.TaskID(job.AttemptID.String()))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	if err != nil {
		return diagnostics.At(fmt.Errorf("enqueue %s job: %w", queueName, err))
	}
	return nil
}
