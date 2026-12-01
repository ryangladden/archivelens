package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/database"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type errorBody struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Retried   int               `json:"retried,omitempty"`
}

type errorLogIDs struct {
	DocumentID uuid.UUID
	JobID      uuid.UUID
	AttemptID  uuid.UUID
	Operation  string // internal callback operation, assigned from a fixed route allowlist
}

func writeError(c *gin.Context, status int, code, message string) {
	writeErrorWithCause(c, status, code, message, nil)
}

func writeInternalError(c *gin.Context, err error, message string, ids ...errorLogIDs) {
	writeErrorWithCause(c, http.StatusInternalServerError, "internal_error", message, err, ids...)
}

func queueUnavailableError(c *gin.Context, cause error, message string, jobID, attemptID uuid.UUID, documentIDs ...uuid.UUID) apiError {
	setOutcomeCode(c, "queue_unavailable")
	event := serverErrorEvent(c, http.StatusServiceUnavailable, "queue_unavailable", cause).
		Str("operation", "enqueue_job").Str("dispatch_state", "durable_pending").Bool("retryable", true).
		Str("queue_category", diagnostics.QueueCategory(cause)).
		Str("job_id", jobID.String()).Str("attempt_id", attemptID.String())
	var dispatch *jobs.QueueDispatchError
	if errors.As(cause, &dispatch) && dispatch.DocumentID != uuid.Nil {
		event = event.Str("document_id", dispatch.DocumentID.String())
	} else if len(documentIDs) > 0 && documentIDs[0] != uuid.Nil {
		event = event.Str("document_id", documentIDs[0].String())
	}
	event.Msg("durable job saved; enqueue deferred")
	return apiError{Code: "queue_unavailable", Message: message, RequestID: requestID(c)}
}

func writeErrorWithCause(c *gin.Context, status int, code, message string, cause error, ids ...errorLogIDs) {
	requestID := requestID(c)
	setOutcomeCode(c, code)
	if status >= 500 {
		event := serverErrorEvent(c, status, code, cause)
		var workerFailure *diagnostics.WorkerHTTPFailure
		hasWorkerOperation := errors.As(cause, &workerFailure)
		if len(ids) > 0 {
			if ids[0].Operation != "" && !hasWorkerOperation {
				event = event.Str("operation", ids[0].Operation)
			} else if storageOperation := storageOperation(cause); storageOperation != "" && !hasWorkerOperation {
				event = event.Str("operation", storageOperation)
			}
		} else if storageOperation := storageOperation(cause); storageOperation != "" && !hasWorkerOperation {
			event = event.Str("operation", storageOperation)
		}
		var artifact *jobs.RequiredArtifactCheckFailure
		if errors.As(cause, &artifact) {
			event = event.Str("artifact_kind", safeRequiredArtifactKind(artifact.Kind)).Str("storage_category", "uncertain")
		}
		if len(ids) > 0 {
			if ids[0].DocumentID != uuid.Nil {
				event = event.Str("document_id", ids[0].DocumentID.String())
			}
			if ids[0].JobID != uuid.Nil {
				event = event.Str("job_id", ids[0].JobID.String())
			}
			if ids[0].AttemptID != uuid.Nil {
				event = event.Str("attempt_id", ids[0].AttemptID.String())
			}
		}
		event.Msg("request failed")
	}
	c.JSON(status, errorBody{Error: apiError{Code: code, Message: message, RequestID: requestID}})
}

func serverErrorEvent(c *gin.Context, status int, code string, cause error) *zerolog.Event {
	event := log.Error().
		Str("event", "operational_failure").
		Str("request_id", requestID(c)).
		Str("method", safeMethod(c.Request.Method)).
		Str("route", routeTemplate(c)).
		Int("status", status).
		Str("code", code)
	if trace := codeTrace(); len(trace) > 0 {
		event = event.Strs("code_trace", trace)
	}
	if cause != nil {
		if origin := diagnostics.Location(cause); origin != "" {
			event = event.Str("cause_origin", origin)
		}
		outerType := fmt.Sprintf("%T", cause)
		event = event.Str("error_type", outerType)
		if causeType := diagnostics.CauseType(cause); causeType != outerType {
			event = event.Str("cause_type", causeType)
		}
		var pgError *pgconn.PgError
		if errors.As(cause, &pgError) {
			state := database.SafeSQLState(cause)
			event = event.Str("sql_state", state)
			if state != "unknown" && pgError.Position > 0 && pgError.Position <= 100000 {
				event = event.Int("sql_position", int(pgError.Position))
			}
		}
		var validation *diagnostics.ValidationFailure
		if errors.As(cause, &validation) {
			stage, reason := safeDiscoveryValidation(validation.Stage, validation.Reason)
			event = event.Str("validation_stage", stage).Str("validation_reason", reason)
		}
		var worker *diagnostics.WorkerHTTPFailure
		if errors.As(cause, &worker) {
			operation := "worker_http"
			if worker.Operation == "embed_query" || worker.Operation == "transcribe_line" || worker.Operation == "discovery_interpret" || worker.Operation == "discovery_suggestions" {
				operation = worker.Operation
			}
			event = event.Str("operation", operation).Str("worker_category", worker.Category)
			if worker.Status >= 100 && worker.Status <= 599 {
				event = event.Int("worker_http_status", worker.Status)
			}
		}
		var storageFailure *platformstorage.OperationError
		if errors.As(cause, &storageFailure) {
			details := platformstorage.ObjectFailureDetails(cause)
			event = event.Str("storage_operation", safeStorageOperation(details.Operation)).Str("s3_error_code", details.Code).Str("transport_category", details.Transport)
			if details.Status != 0 {
				event = event.Int("s3_http_status", details.Status)
			}
		}
		var netError *net.OpError
		if errors.As(cause, &netError) {
			switch netError.Op {
			case "dial", "read", "write":
				event = event.Str("network_operation", netError.Op)
			default:
				event = event.Str("network_operation", "unknown")
			}
		}
		if errors.Is(cause, context.DeadlineExceeded) {
			event = event.Str("cause_category", "deadline_exceeded")
		} else if errors.Is(cause, context.Canceled) {
			event = event.Str("cause_category", "canceled")
		}
	}
	return event
}

// Only these fixed Go validation branches may become diagnostic labels.
// Unrecognized values never enter logs, even when a wrapped error is forged.
func safeDiscoveryValidation(stage, reason string) (string, string) {
	switch stage {
	case "assisted_intent", "assisted_interpretation":
		if reason == "invalid_shape" {
			return stage, reason
		}
	case "assisted_provenance":
		if reason == "invalid_reference_date" || reason == "invalid_worker_header" {
			return stage, reason
		}
	case "assisted_inspection":
		if reason == "invalid_inspection" {
			return stage, reason
		}
	case "assisted_mapping":
		switch reason {
		case "invalid_relationship_field", "invalid_relationship_value", "invalid_document_type", "invalid_date_range":
			return stage, reason
		}
	case "legacy_provenance":
		if reason == "invalid_worker_header" {
			return stage, reason
		}
	case "legacy_criteria":
		if reason == "invalid_criteria" {
			return stage, reason
		}
	case "legacy_anchor":
		if reason == "unquoted_phrase" {
			return stage, reason
		}
	}
	return "unknown", "unknown"
}

func safeStorageOperation(operation string) string {
	switch operation {
	case "presign_put", "head_object", "get_object", "read_object_prefix":
		return operation
	default:
		return "unknown"
	}
}

func storageOperation(cause error) string {
	var failure *platformstorage.OperationError
	if errors.As(cause, &failure) {
		return safeStorageOperation(platformstorage.ObjectFailureDetails(cause).Operation)
	}
	return ""
}

// codeTrace records only code locations, never stack arguments, URL queries, or error text.
func codeTrace() []string {
	pcs := make([]uintptr, 32)
	count := runtime.Callers(2, pcs)
	frames := runtime.CallersFrames(pcs[:count])
	locations := make([]string, 0, 8)
	for len(locations) < 8 {
		frame, more := frames.Next()
		if index := strings.Index(frame.File, "/apps/server/"); index >= 0 && !strings.HasSuffix(frame.File, "/httpapi/errors.go") {
			locations = append(locations, fmt.Sprintf("%s:%d %s", frame.File[index+1:], frame.Line, frame.Function))
		}
		if !more {
			break
		}
	}
	return locations
}

func safeRecovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		setOutcomeCode(c, "internal_error")
		serverErrorEvent(c, http.StatusInternalServerError, "internal_error", nil).
			Str("panic_type", fmt.Sprintf("%T", recovered)).
			Msg("request panicked")
		c.AbortWithStatusJSON(http.StatusInternalServerError, errorBody{Error: apiError{
			Code: "internal_error", Message: "The request could not be completed.", RequestID: requestID(c),
		}})
	})
}

func writeValidationError(c *gin.Context, fields map[string]string) {
	setOutcomeCode(c, "validation_failed")
	c.JSON(400, errorBody{Error: apiError{
		Code: "validation_failed", Message: "One or more fields are invalid.", Fields: fields, RequestID: requestID(c),
	}})
}
