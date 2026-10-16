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
}

func writeError(c *gin.Context, status int, code, message string) {
	writeErrorWithCause(c, status, code, message, nil)
}

func writeInternalError(c *gin.Context, err error, message string) {
	writeErrorWithCause(c, http.StatusInternalServerError, "internal_error", message, err)
}

func queueUnavailableError(c *gin.Context, cause error, message string, jobID, attemptID uuid.UUID) apiError {
	serverErrorEvent(c, http.StatusServiceUnavailable, "queue_unavailable", cause).
		Str("job_id", jobID.String()).
		Str("attempt_id", attemptID.String()).
		Msg("request failed")
	return apiError{Code: "queue_unavailable", Message: message, RequestID: requestID(c)}
}

func writeErrorWithCause(c *gin.Context, status int, code, message string, cause error) {
	requestID := requestID(c)
	if status >= 500 {
		serverErrorEvent(c, status, code, cause).Msg("request failed")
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
		var origin *diagnostics.Origin
		if errors.As(cause, &origin) {
			event = event.Str("cause_origin", origin.Location())
		}
		outerType := fmt.Sprintf("%T", cause)
		event = event.Str("error_type", outerType)
		if causeType := rootErrorType(cause); causeType != outerType {
			event = event.Str("cause_type", causeType)
		}
		var pgError *pgconn.PgError
		if errors.As(cause, &pgError) {
			event = event.Str("sql_state", pgError.Code)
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

// rootErrorType follows wrappers without logging their messages. For errors
// wrapping multiple causes, the last branch is the operational cause.
func rootErrorType(err error) string {
	for depth := 0; depth < 16; depth++ {
		var next error
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) > 0 {
				next = causes[len(causes)-1]
			}
		} else {
			next = errors.Unwrap(err)
		}
		if next == nil {
			break
		}
		err = next
	}
	return fmt.Sprintf("%T", err)
}

func writeValidationError(c *gin.Context, fields map[string]string) {
	c.JSON(400, errorBody{Error: apiError{
		Code: "validation_failed", Message: "One or more fields are invalid.", Fields: fields, RequestID: requestID(c),
	}})
}
