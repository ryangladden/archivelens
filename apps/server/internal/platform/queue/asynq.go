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
	ArtifactJobType       = "document:artifacts"
	TranscriptionJobType  = "document:transcription"
	NormalizationJobType  = "document:normalization"
	SegmentationJobType   = "document:segmentation"
	ClassificationJobType = "document:classification"
	EmbeddingJobType      = "document:embedding"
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
	return c.enqueue(ctx, ArtifactJobType, "artifacts", "artifact", job.AttemptID, job)
}

func (c *Client) EnqueueTranscription(ctx context.Context, job jobs.QueuedJob) error {
	return c.enqueue(ctx, TranscriptionJobType, "transcription", "transcription", job.AttemptID, job)
}

func (c *Client) EnqueueJob(ctx context.Context, job jobs.QueuedJob) error {
	switch job.JobType {
	case "transcription":
		return c.EnqueueTranscription(ctx, job)
	case "artifacts":
		return c.EnqueueArtifact(ctx, ArtifactJob{JobID: job.JobID, AttemptID: job.AttemptID, DocumentID: job.DocumentID})
	case "normalization":
		return c.enqueue(ctx, NormalizationJobType, "normalization", "normalization", job.AttemptID, job)
	case "segmentation":
		return c.enqueue(ctx, SegmentationJobType, "segmentation", "segmentation", job.AttemptID, job)
	case "classification":
		return c.enqueue(ctx, ClassificationJobType, "classification", "classification", job.AttemptID, job)
	case "embedding":
		return c.enqueue(ctx, EmbeddingJobType, "embedding", "embedding", job.AttemptID, job)
	default:
		return diagnostics.At(fmt.Errorf("unsupported retry job type %q", job.JobType))
	}
}

func (c *Client) enqueue(ctx context.Context, taskType, queueName, name string, attemptID uuid.UUID, job any) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return diagnostics.At(fmt.Errorf("marshal %s job: %w", name, err))
	}
	_, err = c.client.EnqueueContext(ctx, asynq.NewTask(taskType, payload), asynq.MaxRetry(5), asynq.Queue(queueName), asynq.TaskID(attemptID.String()))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	if err != nil {
		return diagnostics.At(fmt.Errorf("enqueue %s job: %w", name, err))
	}
	return nil
}
