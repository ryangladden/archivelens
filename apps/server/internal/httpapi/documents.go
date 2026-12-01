package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type DocumentHandler struct {
	service       *documents.Service
	jobs          *jobs.Service
	recovery      *jobs.LineRecoveryService
	uploadReports uploadReports
}

func NewDocumentHandler(service *documents.Service, jobService *jobs.Service, recovery *jobs.LineRecoveryService) *DocumentHandler {
	return &DocumentHandler{service: service, jobs: jobService, recovery: recovery}
}

func (h *DocumentHandler) Create(c *gin.Context) {
	var input struct {
		Title            string                  `json:"title" binding:"required"`
		DocumentType     string                  `json:"document_type" binding:"required"`
		Medium           string                  `json:"medium" binding:"required"`
		Date             *string                 `json:"date"`
		Location         *string                 `json:"location"`
		OriginalFilename string                  `json:"original_filename"`
		DeclaredMIMEType string                  `json:"declared_mime_type"`
		Sources          []documents.SourceInput `json:"sources"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Document metadata is invalid."})
		return
	}
	var documentDate *time.Time
	if input.Date != nil {
		parsed, err := time.Parse("2006-01-02", *input.Date)
		if err != nil {
			writeValidationError(c, map[string]string{"date": "Use YYYY-MM-DD format."})
			return
		}
		documentDate = &parsed
	}
	document, err := h.service.Create(c.Request.Context(), authenticatedUser(c).ID, documents.CreateInput{
		Title: input.Title, DocumentType: input.DocumentType, Medium: input.Medium,
		Date: documentDate, Location: input.Location, OriginalFilename: input.OriginalFilename,
		DeclaredMIMEType: input.DeclaredMIMEType,
		Sources:          input.Sources,
	})
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusCreated, document)
}

func (h *DocumentHandler) Search(c *gin.Context) {
	var input struct {
		Mode  string `json:"mode"`
		Query string `json:"query"`
		Fuzzy bool   `json:"fuzzy"`
		Page  int    `json:"page"`
		Limit int    `json:"limit"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Search request is invalid."})
		return
	}
	if input.Mode != "exact" && input.Mode != "semantic" {
		writeValidationError(c, map[string]string{"mode": "Choose exact or semantic search."})
		return
	}
	var result documents.SearchPage
	var err error
	if input.Mode == "semantic" {
		if input.Page > 1 {
			writeValidationError(c, map[string]string{"page": "Semantic search returns its best matches on one page."})
			return
		}
		result, err = h.service.SemanticSearch(c.Request.Context(), authenticatedUser(c).ID, input.Query, input.Limit)
	} else {
		result, err = h.service.Search(c.Request.Context(), authenticatedUser(c).ID, input.Query, input.Fuzzy, input.Page, input.Limit)
	}
	if errors.Is(err, documents.ErrInvalidSearch) {
		writeValidationError(c, map[string]string{"query": "Enter a search phrase of 1 to 200 characters."})
		return
	}
	if errors.Is(err, documents.ErrSemanticSearchUnavailable) {
		var worker *diagnostics.WorkerHTTPFailure
		if errors.As(err, &worker) {
			writeErrorWithCause(c, http.StatusServiceUnavailable, "semantic_search_unavailable", "Semantic search is temporarily unavailable. Try exact text search instead.", err)
		} else {
			writeError(c, http.StatusServiceUnavailable, "semantic_search_unavailable", "Semantic search is temporarily unavailable. Try exact text search instead.")
		}
		return
	}
	if err != nil {
		writeInternalError(c, err, "Search could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DocumentHandler) List(c *gin.Context) {
	page := queryInt(c, "page", 1)
	limit := queryInt(c, "limit", 20)
	result, err := h.service.List(c.Request.Context(), authenticatedUser(c).ID, page, limit)
	if err != nil {
		writeInternalError(c, err, "Documents could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DocumentHandler) Classifications(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	result, err := h.jobs.DocumentClassifications(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if errors.Is(err, jobs.ErrNotFound) {
		writeError(c, http.StatusNotFound, "not_found", "Document not found.")
		return
	}
	if err != nil {
		writeInternalError(c, err, "Tags could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DocumentHandler) Reclassify(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	queued, err := h.jobs.Reclassify(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if errors.Is(err, jobs.ErrQueueUnavailable) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"job": queued, "error": queueUnavailableError(c, err, "Reclassification was saved and will be dispatched when the queue is available.", queued.JobID, queued.AttemptID)})
		return
	}
	if errors.Is(err, jobs.ErrForbidden) {
		writeError(c, http.StatusForbidden, "forbidden", "This document cannot be reclassified by your account.")
		return
	}
	if errors.Is(err, jobs.ErrNotFound) {
		writeError(c, http.StatusNotFound, "not_found", "Document not found.")
		return
	}
	if errors.Is(err, jobs.ErrInvalidState) {
		writeError(c, http.StatusConflict, "invalid_state", "Segmentation must be complete and no reclassification can be running.")
		return
	}
	if err != nil {
		writeInternalError(c, err, "Reclassification could not be started.")
		return
	}
	c.JSON(http.StatusAccepted, queued)
}

func (h *DocumentHandler) ListRecoveredLineDrafts(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	items, err := h.recovery.Drafts(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeLineRecoveryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *DocumentHandler) DeleteRecoveredLineDraft(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	draftID, ok := pathUUID(c, "draft_id")
	if !ok {
		return
	}
	if err := h.recovery.DeleteDraft(c.Request.Context(), authenticatedUser(c).ID, documentID, draftID); err != nil {
		h.writeLineRecoveryError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DocumentHandler) Get(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	document, err := h.service.Get(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, document)
}

func (h *DocumentHandler) UpdateMetadata(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		Date          json.RawMessage `json:"date"`
		DatePrecision json.RawMessage `json:"date_precision"`
		Location      json.RawMessage `json:"location"`
		DocumentType  json.RawMessage `json:"document_type"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Provide a date, location, or document type update."})
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeValidationError(c, map[string]string{"body": "Provide one metadata update."})
		return
	}
	provided := 0
	for _, field := range []json.RawMessage{input.Date, input.Location, input.DocumentType} {
		if len(field) > 0 {
			provided++
		}
	}
	if provided != 1 || len(input.DatePrecision) > 0 && len(input.Date) == 0 {
		writeValidationError(c, map[string]string{"body": "Provide exactly one date, location, or document type update."})
		return
	}
	var err error
	if len(input.Date) > 0 {
		var dateString string
		if err := json.Unmarshal(input.Date, &dateString); err != nil || string(input.Date) == "null" {
			writeValidationError(c, map[string]string{"date": "Use YYYY-MM-DD format."})
			return
		}
		precision := "day"
		if len(input.DatePrecision) > 0 {
			if err := json.Unmarshal(input.DatePrecision, &precision); err != nil || string(input.DatePrecision) == "null" || precision != "day" && precision != "year" {
				writeValidationError(c, map[string]string{"date_precision": "Choose day or year precision."})
				return
			}
		}
		layout := "2006-01-02"
		if precision == "year" {
			layout = "2006"
		}
		date, parseErr := time.Parse(layout, dateString)
		if parseErr != nil || date.Format(layout) != dateString || date.Year() < 1 {
			writeValidationError(c, map[string]string{"date": "Use YYYY-MM-DD for a day or YYYY with explicit year precision."})
			return
		}
		if precision == "year" {
			err = h.service.SetYearDate(c.Request.Context(), authenticatedUser(c).ID, documentID, date.Year())
		} else {
			err = h.service.SetDate(c.Request.Context(), authenticatedUser(c).ID, documentID, date)
		}
	} else if len(input.Location) > 0 {
		var location string
		if err := json.Unmarshal(input.Location, &location); err != nil || string(input.Location) == "null" {
			writeValidationError(c, map[string]string{"location": "Provide a location of at most 255 characters."})
			return
		}
		location = strings.TrimSpace(location)
		if location == "" || len([]rune(location)) > 255 {
			writeValidationError(c, map[string]string{"location": "Provide a location of at most 255 characters."})
			return
		}
		err = h.service.SetLocation(c.Request.Context(), authenticatedUser(c).ID, documentID, location)
	} else {
		var documentType string
		if err := json.Unmarshal(input.DocumentType, &documentType); err != nil || string(input.DocumentType) == "null" {
			writeValidationError(c, map[string]string{"document_type": "Choose a supported document type."})
			return
		}
		err = h.service.SetType(c.Request.Context(), authenticatedUser(c).ID, documentID, documentType)
	}
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DocumentHandler) PrepareUpload(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	prepared, err := h.service.PrepareUpload(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeUploadStorageError(c, documentID, err)
		return
	}
	attemptID := h.uploadReports.prepare(authenticatedUser(c).ID, documentID, prepared)
	c.JSON(http.StatusOK, gin.H{"items": prepared.Items, "expires_at": prepared.ExpiresAt, "upload_attempt_id": attemptID.String()})
}

func (h *DocumentHandler) CompleteUpload(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	job, err := h.service.CompleteUpload(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		if job.ID != uuid.Nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"job": job, "error": queueUnavailableError(c, err, "The job is durable and will be dispatched when the queue is available.", job.ID, job.CurrentAttemptID, job.DocumentID),
			})
			return
		}
		h.writeUploadStorageError(c, documentID, err)
		return
	}
	c.JSON(http.StatusAccepted, job)
}

// Only storage failures occurring after upload authorization get a document ID
// in the operational event. Other error paths keep their existing contracts.
func (h *DocumentHandler) writeUploadStorageError(c *gin.Context, documentID uuid.UUID, err error) {
	if errors.Is(err, documents.ErrInvalidUpload) {
		h.writeDocumentError(c, err)
		return
	}
	var storageFailure *platformstorage.OperationError
	if errors.As(err, &storageFailure) {
		writeErrorWithCause(c, http.StatusServiceUnavailable, "storage_unavailable", "Object storage is temporarily unavailable. Retry the upload.", err, errorLogIDs{DocumentID: documentID})
		return
	}
	h.writeDocumentError(c, err)
}

func (h *DocumentHandler) Processing(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	jobs, err := h.service.Processing(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": jobs})
}

func (h *DocumentHandler) Pages(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	pages, err := h.service.Pages(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": pages})
}

func (h *DocumentHandler) Artifact(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	kind := c.Param("kind")
	if kind != "original" && kind != "thumbnail" && kind != "preview" && kind != "pdf" && kind != "continuous_html" {
		writeError(c, http.StatusNotFound, "not_found", "Artifact not found.")
		return
	}
	url, expiresAt, err := h.service.ArtifactURL(c.Request.Context(), authenticatedUser(c).ID, documentID, kind)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": url, "expires_at": expiresAt})
}

func (h *DocumentHandler) Retranscribe(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		KeepRecoveredLines *bool `json:"keep_recovered_lines" binding:"required"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if err := c.ShouldBindJSON(&input); err != nil || input.KeepRecoveredLines == nil {
		writeValidationError(c, map[string]string{"keep_recovered_lines": "Choose whether to keep add-a-line changes."})
		return
	}
	queued, err := h.jobs.StartRetranscription(c.Request.Context(), authenticatedUser(c).ID, documentID, *input.KeepRecoveredLines)
	if err != nil {
		var dispatchErr *jobs.QueueDispatchError
		if errors.As(err, &dispatchErr) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"job": queued, "error": queueUnavailableError(c, err, "Re-transcription is queued and will dispatch when the queue is available.", queued.JobID, queued.AttemptID)})
			return
		}
		switch {
		case errors.Is(err, jobs.ErrProcessingActive):
			writeError(c, http.StatusConflict, "processing_active", "Wait for the current processing job to finish before re-transcribing.")
		case errors.Is(err, jobs.ErrInvalidState):
			writeError(c, http.StatusConflict, "not_transcribable", "Only a processed OCR document can be re-transcribed.")
		default:
			h.writeDocumentError(c, err)
		}
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job": queued})
}

func (h *DocumentHandler) Transcription(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	transcription, err := h.service.Transcription(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, transcription)
}

func (h *DocumentHandler) Suggestions(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	items, err := h.service.Suggestions(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *DocumentHandler) ReviewSuggestion(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	suggestionID, ok := pathUUID(c, "suggestion_id")
	if !ok {
		return
	}
	var input jobs.SuggestionReviewInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Suggestion review is invalid."})
		return
	}
	result, err := h.jobs.ReviewSuggestion(c.Request.Context(), authenticatedUser(c).ID, documentID, suggestionID, input)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DocumentHandler) ProposeSuggestion(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.SuggestionProposalInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Suggestion is invalid."})
		return
	}
	result, err := h.jobs.ProposeSuggestion(c.Request.Context(), authenticatedUser(c).ID, documentID, input)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

func (h *DocumentHandler) UpdateSpanText(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.TextUpdateInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Text edit is invalid."})
		return
	}
	result, err := h.jobs.UpdateSpanText(c.Request.Context(), authenticatedUser(c).ID, documentID, input)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DocumentHandler) PreviewRecoveredLine(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.LinePreviewInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Choose four corners around one line."})
		return
	}
	result, err := h.recovery.Preview(c.Request.Context(), authenticatedUser(c).ID, documentID, input)
	if err != nil {
		h.writeLineRecoveryError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, result)
}

func (h *DocumentHandler) ConfirmRecoveredLine(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input jobs.RecoveredLineInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The recovered line is invalid."})
		return
	}
	result, err := h.recovery.Confirm(c.Request.Context(), authenticatedUser(c).ID, documentID, input)
	if err != nil {
		h.writeLineRecoveryError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

func (h *DocumentHandler) writeLineRecoveryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Document not found.")
	case errors.Is(err, jobs.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "You need edit access to add a missing line.")
	case errors.Is(err, jobs.ErrInvalidLine):
		writeError(c, http.StatusUnprocessableEntity, "invalid_line", "Choose four corners around one line and enter up to 2,000 characters.")
	case errors.Is(err, jobs.ErrLineExists):
		writeError(c, http.StatusConflict, "line_already_added", "A line already exists at these corners. Reload the document to review it.")
	case errors.Is(err, jobs.ErrLineDraftLimit):
		writeError(c, http.StatusConflict, "line_draft_limit", "Review your existing line drafts before requesting more transcription.")
	case errors.Is(err, jobs.ErrInvalidArtifact):
		writeError(c, http.StatusUnprocessableEntity, "no_line_text", "No readable text was found. Adjust the corners or enter the line manually.")
	case errors.Is(err, jobs.ErrLineOCRUnavailable):
		writeError(c, http.StatusServiceUnavailable, "line_ocr_unavailable", "Automatic transcription is unavailable. You can enter the line manually.")
	case errors.Is(err, jobs.ErrInvalidState):
		writeError(c, http.StatusConflict, "transcription_changed", "The transcription changed. Reload the document and try again.")
	default:
		writeInternalError(c, err, "The line could not be processed.")
	}
}

func (h *DocumentHandler) writeDocumentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, documents.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Document not found.")
	case errors.Is(err, documents.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "You cannot modify this document.")
	case errors.Is(err, documents.ErrInvalidDate):
		writeValidationError(c, map[string]string{"date": "Use YYYY-MM-DD format."})
	case errors.Is(err, documents.ErrInvalidType):
		writeError(c, http.StatusUnprocessableEntity, "invalid_document_type", "Choose a supported document type.")
	case errors.Is(err, documents.ErrInvalidLocation):
		writeValidationError(c, map[string]string{"location": "Provide a location of at most 255 characters."})
	case errors.Is(err, jobs.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "You need edit access to change document text or review suggestions.")
	case errors.Is(err, jobs.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Document or suggestion not found.")
	case errors.Is(err, jobs.ErrInvalidSuggestion):
		writeError(c, http.StatusUnprocessableEntity, "invalid_suggestion_review", "Choose accept, reject, or provide a non-empty replacement of at most 2,000 characters.")
	case errors.Is(err, jobs.ErrInvalidProposal):
		writeError(c, http.StatusUnprocessableEntity, "invalid_suggestion", "Choose text from the current normalized document and provide a different replacement of at most 2,000 characters.")
	case errors.Is(err, jobs.ErrInvalidLine):
		writeError(c, http.StatusUnprocessableEntity, "invalid_line", "A recovered line cannot exceed 2,000 characters.")
	case errors.Is(err, jobs.ErrProposalConflict):
		writeError(c, http.StatusConflict, "suggestion_source_changed", "The selected text has changed. Reload the document and try again.")
	case errors.Is(err, jobs.ErrInvalidState), errors.Is(err, jobs.ErrStaleAttempt):
		writeError(c, http.StatusConflict, "suggestion_not_reviewable", "This suggestion is no longer available for review.")
	case errors.Is(err, documents.ErrUploadTooLarge):
		writeError(c, http.StatusRequestEntityTooLarge, "upload_too_large", "The uploaded file exceeds the configured limit.")
	case errors.Is(err, documents.ErrInvalidUpload):
		writeError(c, http.StatusUnprocessableEntity, "invalid_upload", "Choose one supported document, or an ordered set of supported image pages.")
	default:
		writeInternalError(c, err, "The request could not be completed.")
	}
}

func pathUUID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		writeValidationError(c, map[string]string{name: "Must be a UUID."})
		return uuid.Nil, false
	}
	return id, true
}

func queryInt(c *gin.Context, name string, fallback int) int {
	value, err := strconv.Atoi(c.Query(name))
	if err != nil {
		return fallback
	}
	return value
}
