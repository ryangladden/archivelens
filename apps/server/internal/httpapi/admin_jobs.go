package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type AdminJobHandler struct{ service *jobs.Service }

func NewAdminJobHandler(service *jobs.Service) *AdminJobHandler {
	return &AdminJobHandler{service: service}
}
func (h *AdminJobHandler) List(c *gin.Context) {
	dashboard, err := h.service.AdminDashboard(c.Request.Context())
	if err != nil {
		writeInternalError(c, err, "Jobs could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, dashboard)
}
func (h *AdminJobHandler) Retry(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	if err := h.service.RetryJob(c.Request.Context(), jobID); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
func (h *AdminJobHandler) RetryAll(c *gin.Context) {
	var input struct {
		JobType string `json:"job_type" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"job_type": "Job type is required."})
		return
	}
	count, err := h.service.RetryJobs(c.Request.Context(), input.JobType)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"retried": count})
}
func (h *AdminJobHandler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, jobs.ErrNotFound), errors.Is(err, jobs.ErrStaleAttempt):
		writeError(c, http.StatusConflict, "not_retryable", "The job is no longer eligible for retry.")
	case errors.Is(err, jobs.ErrRetryExhausted):
		writeError(c, http.StatusConflict, "retry_exhausted", "The job has reached its retry limit.")
	case errors.Is(err, jobs.ErrInvalidState):
		writeValidationError(c, map[string]string{"job_type": "Job type must be all, artifacts, transcription, normalization, segmentation, classification, or embedding."})
	case errors.Is(err, jobs.ErrQueueUnavailable):
		message := "The durable retry was created and will dispatch when the queue is available."
		var dispatchErr *jobs.QueueDispatchError
		if errors.As(err, &dispatchErr) {
			responseError := queueUnavailableError(c, err, message, dispatchErr.JobID, dispatchErr.AttemptID)
			if dispatchErr.Retried > 0 {
				responseError.Retried = dispatchErr.Retried
				responseError.Message = "Bulk retry saved " + strconv.Itoa(dispatchErr.Retried) + " durable retries; dispatch is incomplete and will resume when the queue is available."
			}
			c.JSON(http.StatusServiceUnavailable, errorBody{Error: responseError})
			return
		}
		writeErrorWithCause(c, http.StatusServiceUnavailable, "queue_unavailable", message, err)
	default:
		writeInternalError(c, err, "The job could not be retried.")
	}
}
