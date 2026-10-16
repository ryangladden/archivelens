package httpapi

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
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

func queueUnavailableError(c *gin.Context, message string, jobID, attemptID uuid.UUID) apiError {
	serverErrorEvent(c, http.StatusServiceUnavailable, "queue_unavailable", nil).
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
		Str("path", c.Request.URL.Path).
		Int("status", status).
		Str("code", code)
	if cause != nil {
		outerType := fmt.Sprintf("%T", cause)
		event = event.Str("error_type", outerType)
		if causeType := rootErrorType(cause); causeType != outerType {
			event = event.Str("cause_type", causeType)
		}
	}
	return event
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
