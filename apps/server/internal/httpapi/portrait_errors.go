package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

// This boundary owns the one operational event. Expected malformed image data
// and authorization failures remain ordinary request outcomes without a second
// failure event. A recognized missing object retains its storage cause and a
// bounded warning; ambiguous S3/validator failures are never a 422.
func (h *PersonHandler) writePortraitError(c *gin.Context, personID uuid.UUID, err error) {
	var failure *persons.PortraitFailure
	if !errors.As(err, &failure) {
		h.writeError(c, err)
		return
	}
	status, code, message := http.StatusServiceUnavailable, "portrait_unavailable", "Portrait processing is temporarily unavailable. Try again."
	switch failure.Category {
	case "missing_object":
		status, code, message = http.StatusUnprocessableEntity, "invalid_portrait", "Choose a matching PNG or JPEG portrait."
	case "storage_unavailable":
		code = "storage_unavailable"
	case "validator_unavailable":
		code = "portrait_validator_unavailable"
	case "database_unavailable":
		status, code, message = http.StatusInternalServerError, "internal_error", "The request could not be completed."
	default:
		writeInternalError(c, err, "The request could not be completed.")
		return
	}
	event := portraitFailureEvent(c, status, code, err, personID, failure)
	event.Msg("portrait processing failed")
	setOutcomeCode(c, code)
	c.JSON(status, errorBody{Error: apiError{Code: code, Message: message, RequestID: requestID(c)}})
}
func portraitFailureEvent(c *gin.Context, status int, code string, err error, personID uuid.UUID, failure *persons.PortraitFailure) *zerolog.Event {
	var event *zerolog.Event
	if status < 500 {
		audit := log.Logger.Level(zerolog.TraceLevel)
		event = audit.Warn().Str("event", "operational_failure").Str("request_id", requestID(c)).Str("method", safeMethod(c.Request.Method)).Str("route", routeTemplate(c)).Int("status", status).Str("code", code)
	} else {
		event = serverErrorEvent(c, status, code, err)
	}
	operation := "portrait_processing"
	switch failure.Operation {
	case "prepare_portrait_state", "load_prepared_portrait", "check_portrait_permission", "presign_portrait_put", "load_portrait_object", "inspect_portrait", "presign_portrait_validation", "validate_portrait", "complete_portrait_state":
		operation = failure.Operation
	}
	category := "unknown"
	switch failure.Category {
	case "missing_object", "storage_unavailable", "validator_unavailable", "database_unavailable":
		category = failure.Category
	}
	event = event.Str("person_id", personID.String()).Str("operation", operation).Str("portrait_category", category)
	if failure.Variant == "portrait" || failure.Variant == "thumbnail" {
		event = event.Str("variant", failure.Variant)
	}
	if status < 500 { // serverErrorEvent already adds safe cause metadata on 5xx
		if origin := diagnostics.Location(err); origin != "" {
			event = event.Str("cause_origin", origin)
		}
		details := platformstorage.ObjectFailureDetails(err)
		event = event.Str("s3_error_code", details.Code).Str("transport_category", details.Transport)
		if details.Status != 0 {
			event = event.Int("s3_http_status", details.Status)
		}
	}
	if failure.Status >= 100 && failure.Status <= 599 {
		event = event.Int("worker_http_status", failure.Status)
	}
	return event
}
