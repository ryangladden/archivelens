package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type InternalJobHandler struct {
	service   *jobs.Service
	admission OllamaAdmission
}

func NewInternalJobHandler(service *jobs.Service) *InternalJobHandler {
	return &InternalJobHandler{service: service}
}

func (h *InternalJobHandler) Get(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	attemptID, err := uuid.Parse(c.Query("attempt_id"))
	if err != nil {
		writeValidationError(c, map[string]string{"attempt_id": "A current attempt UUID is required."})
		return
	}
	details, err := h.service.DispatchDetails(c.Request.Context(), jobID, attemptID)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: attemptID})
		return
	}
	c.JSON(http.StatusOK, details)
}

func (h *InternalJobHandler) UpdateState(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	var update jobs.StateUpdate
	if err := c.ShouldBindJSON(&update); err != nil || update.AttemptID == uuid.Nil {
		writeValidationError(c, map[string]string{"body": "attempt_id and state are required."})
		return
	}
	if err := h.service.UpdateState(c.Request.Context(), jobID, update); err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: update.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) Heartbeat(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	var input struct {
		AttemptID uuid.UUID `json:"attempt_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"attempt_id": "A current attempt UUID is required."})
		return
	}
	if err := h.service.Heartbeat(c.Request.Context(), jobID, input.AttemptID); err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) PrepareArtifactOutputs(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	var input struct {
		AttemptID uuid.UUID                  `json:"attempt_id" binding:"required"`
		Outputs   []jobs.ArtifactOutputInput `json:"outputs" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "attempt_id and outputs are required."})
		return
	}
	outputs, err := h.service.PrepareArtifactOutputs(c.Request.Context(), jobID, input.AttemptID, input.Outputs)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: input.AttemptID})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": outputs})
}

func (h *InternalJobHandler) RecordArtifacts(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		JobID     uuid.UUID            `json:"job_id" binding:"required"`
		AttemptID uuid.UUID            `json:"attempt_id" binding:"required"`
		Artifacts []jobs.ArtifactInput `json:"artifacts" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "job_id, attempt_id, and artifacts are required."})
		return
	}
	if err := h.service.RecordArtifacts(c.Request.Context(), documentID, input.JobID, input.AttemptID, input.Artifacts); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) CompleteArtifacts(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		JobID     uuid.UUID `json:"job_id" binding:"required"`
		AttemptID uuid.UUID `json:"attempt_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "job_id and attempt_id are required."})
		return
	}
	queued, err := h.service.CompleteArtifactJob(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	if errors.Is(err, jobs.ErrQueueUnavailable) {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"job":   queued,
			"error": queueUnavailableError(c, err, "Artifacts are complete and the durable transcription job will be dispatched when the queue is available.", queued.JobID, queued.AttemptID),
		})
		return
	}
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) CompleteProcessing(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		JobID     uuid.UUID `json:"job_id" binding:"required"`
		AttemptID uuid.UUID `json:"attempt_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "job_id and attempt_id are required."})
		return
	}
	jobType, err := h.service.JobType(c.Request.Context(), input.JobID, input.AttemptID)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	var queued jobs.QueuedJob
	var followups []jobs.QueuedJob
	switch jobType {
	case "artifacts":
		queued, err = h.service.CompleteArtifactJob(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	case "transcription":
		queued, err = h.service.CompleteTranscription(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	case "normalization":
		queued, err = h.service.CompleteNormalization(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	case "segmentation":
		followups, err = h.service.CompleteSegmentation(c.Request.Context(), documentID, input.JobID, input.AttemptID)
		if len(followups) > 0 {
			queued = followups[0]
		}
	case "classification":
		err = h.service.CompleteClassification(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	case "embedding":
		err = h.service.CompleteEmbedding(c.Request.Context(), documentID, input.JobID, input.AttemptID)
	default:
		err = jobs.ErrInvalidState
	}
	if errors.Is(err, jobs.ErrQueueUnavailable) {
		var dispatchErr *jobs.QueueDispatchError
		if errors.As(err, &dispatchErr) {
			for _, followup := range followups {
				if followup.JobID == dispatchErr.JobID {
					queued = followup
					break
				}
			}
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"job": queued, "error": queueUnavailableError(c, err, "Processing is complete and the next durable jobs will be dispatched when the queue is available.", queued.JobID, queued.AttemptID)})
		return
	}
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) RecordTranscription(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.TranscriptionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The transcription result is invalid."})
		return
	}
	if err := h.service.RecordTranscription(c.Request.Context(), documentID, input.JobID, input.AttemptID, input); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) CompleteTranscription(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		JobID     uuid.UUID `json:"job_id" binding:"required"`
		AttemptID uuid.UUID `json:"attempt_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "job_id and attempt_id are required."})
		return
	}
	if _, err := h.service.CompleteTranscription(c.Request.Context(), documentID, input.JobID, input.AttemptID); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) ProcessingInput(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	attemptID, err := uuid.Parse(c.Query("attempt_id"))
	if err != nil {
		writeValidationError(c, map[string]string{"attempt_id": "A current attempt UUID is required."})
		return
	}
	input, err := h.service.ProcessingInput(c.Request.Context(), jobID, attemptID)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: attemptID})
		return
	}
	c.JSON(http.StatusOK, input)
}

func (h *InternalJobHandler) ClassificationInput(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	attemptID, err := uuid.Parse(c.Query("attempt_id"))
	if err != nil {
		writeValidationError(c, map[string]string{"attempt_id": "A current attempt UUID is required."})
		return
	}
	input, err := h.service.ClassificationInput(c.Request.Context(), jobID, attemptID)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: attemptID})
		return
	}
	c.JSON(http.StatusOK, input)
}

func (h *InternalJobHandler) EmbeddingInput(c *gin.Context) {
	jobID, ok := pathUUID(c, "job_id")
	if !ok {
		return
	}
	attemptID, err := uuid.Parse(c.Query("attempt_id"))
	if err != nil {
		writeValidationError(c, map[string]string{"attempt_id": "A current attempt UUID is required."})
		return
	}
	input, err := h.service.EmbeddingInput(c.Request.Context(), jobID, attemptID)
	if err != nil {
		h.writeJobError(c, err, errorLogIDs{JobID: jobID, AttemptID: attemptID})
		return
	}
	c.JSON(http.StatusOK, input)
}

func (h *InternalJobHandler) RecordClassification(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.ClassificationBatch
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The classification result is invalid."})
		return
	}
	if err := h.service.RecordClassification(c.Request.Context(), documentID, input); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) RecordEmbeddings(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.EmbeddingBatch
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The embedding result is invalid."})
		return
	}
	if err := h.service.RecordEmbeddings(c.Request.Context(), documentID, input.JobID, input.AttemptID, input); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) RecordNormalization(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.NormalizationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The normalization result is invalid."})
		return
	}
	if err := h.service.RecordNormalization(c.Request.Context(), documentID, input.JobID, input.AttemptID, input); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) RecordSegmentation(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.SegmentationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The segmentation result is invalid."})
		return
	}
	if err := h.service.RecordSegmentation(c.Request.Context(), documentID, input.JobID, input.AttemptID, input); err != nil {
		h.writeJobError(c, err, errorLogIDs{DocumentID: documentID, JobID: input.JobID, AttemptID: input.AttemptID})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *InternalJobHandler) writeJobError(c *gin.Context, err error, ids ...errorLogIDs) {
	switch {
	case errors.Is(err, jobs.ErrQueueUnavailable):
		message := "The failed attempt was recorded and its durable retry will dispatch when the queue is available."
		var dispatchErr *jobs.QueueDispatchError
		if errors.As(err, &dispatchErr) {
			c.JSON(http.StatusServiceUnavailable, errorBody{Error: queueUnavailableError(c, err, message, dispatchErr.JobID, dispatchErr.AttemptID)})
			return
		}
		writeErrorWithCause(c, http.StatusServiceUnavailable, "queue_unavailable", message, err, ids...)
	case errors.Is(err, jobs.ErrStaleAttempt):
		writeError(c, http.StatusConflict, "stale_attempt", "This attempt is no longer current.")
	case errors.Is(err, jobs.ErrInvalidState), errors.Is(err, jobs.ErrInvalidArtifact):
		writeError(c, http.StatusUnprocessableEntity, "invalid_worker_result", err.Error())
	case errors.Is(err, jobs.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Job not found.")
	default:
		writeInternalError(c, err, "The worker result could not be recorded.", ids...)
	}
}
