package jobs

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// For successful mutations with deferred enqueue, the service owns the only
// failure event: the HTTP response remains successful and reconciliation can retry.
func logDeferredQueueDispatch(ctx context.Context, documentID uuid.UUID, queued QueuedJob, cause error) {
	event := log.Error().Str("event", "operational_failure").
		Str("operation", "enqueue_job").Str("code", "queue_unavailable").Str("dispatch_state", "durable_pending").
		Bool("retryable", true).Str("queue_category", diagnostics.QueueCategory(cause)).
		Str("document_id", documentID.String()).Str("job_id", queued.JobID.String()).Str("attempt_id", queued.AttemptID.String()).
		Str("cause_origin", diagnostics.Location(cause)).Str("cause_type", diagnostics.CauseType(cause))
	if id := diagnostics.RequestID(ctx); id != "" {
		event = event.Str("request_id", id)
	}
	event.Msg("durable job saved; enqueue deferred")
}
