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
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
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
}

func writeError(c *gin.Context, status int, code, message string) {
	writeErrorWithCause(c, status, code, message, nil)
}

func writeInternalError(c *gin.Context, err error, message string, ids ...errorLogIDs) {
	writeErrorWithCause(c, http.StatusInternalServerError, "internal_error", message, err, ids...)
}

func queueUnavailableError(c *gin.Context, cause error, message string, jobID, attemptID uuid.UUID) apiError {
	serverErrorEvent(c, http.StatusServiceUnavailable, "queue_unavailable", cause).
		Str("job_id", jobID.String()).
		Str("attempt_id", attemptID.String()).
		Msg("request failed")
	return apiError{Code: "queue_unavailable", Message: message, RequestID: requestID(c)}
}

func writeErrorWithCause(c *gin.Context, status int, code, message string, cause error, ids ...errorLogIDs) {
	requestID := requestID(c)
	if status >= 500 {
		event := serverErrorEvent(c, status, code, cause)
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
		Str("request_id", requestID(c)).
		Str("method", c.Request.Method).
		Str("path", c.FullPath()).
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
			event = event.Str("sql_state", pgError.Code)
			if pgError.Position > 0 {
				event = event.Int("sql_position", int(pgError.Position))
			}
		}
		var netError *net.OpError
		if errors.As(cause, &netError) {
			event = event.Str("network_operation", netError.Op)
		}
		if errors.Is(cause, context.DeadlineExceeded) {
			event = event.Str("cause_category", "deadline_exceeded")
		} else if errors.Is(cause, context.Canceled) {
			event = event.Str("cause_category", "canceled")
		}
	}
	return event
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
		serverErrorEvent(c, http.StatusInternalServerError, "internal_error", nil).
			Str("panic_type", fmt.Sprintf("%T", recovered)).
			Msg("request panicked")
		c.AbortWithStatusJSON(http.StatusInternalServerError, errorBody{Error: apiError{
			Code: "internal_error", Message: "The request could not be completed.", RequestID: requestID(c),
		}})
	})
}

func writeValidationError(c *gin.Context, fields map[string]string) {
	c.JSON(400, errorBody{Error: apiError{
		Code: "validation_failed", Message: "One or more fields are invalid.", Fields: fields, RequestID: requestID(c),
	}})
}
