package httpapi

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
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

func queueUnavailableError(c *gin.Context, message string) apiError {
	logServerError(c, http.StatusServiceUnavailable, "queue_unavailable", nil)
	return apiError{Code: "queue_unavailable", Message: message, RequestID: requestID(c)}
}

func writeErrorWithCause(c *gin.Context, status int, code, message string, cause error) {
	requestID := requestID(c)
	if status >= 500 {
		logServerError(c, status, code, cause)
	}
	c.JSON(status, errorBody{Error: apiError{Code: code, Message: message, RequestID: requestID}})
}

func logServerError(c *gin.Context, status int, code string, cause error) {
	event := log.Error().
		Str("request_id", requestID(c)).
		Str("method", c.Request.Method).
		Str("path", c.Request.URL.Path).
		Int("status", status).
		Str("code", code)
	if cause != nil {
		event = event.Str("error_type", fmt.Sprintf("%T", cause))
	}
	event.Msg("request failed")
}

func writeValidationError(c *gin.Context, fields map[string]string) {
	c.JSON(400, errorBody{Error: apiError{
		Code: "validation_failed", Message: "One or more fields are invalid.", Fields: fields, RequestID: requestID(c),
	}})
}
