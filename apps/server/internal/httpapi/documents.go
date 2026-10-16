package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type DocumentHandler struct{ service *documents.Service }

func NewDocumentHandler(service *documents.Service) *DocumentHandler {
	return &DocumentHandler{service: service}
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

func (h *DocumentHandler) List(c *gin.Context) {
	page := queryInt(c, "page", 1)
	limit := queryInt(c, "limit", 20)
	result, err := h.service.List(c.Request.Context(), authenticatedUser(c).ID, page, limit)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "internal_error", "Documents could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, result)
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

func (h *DocumentHandler) PrepareUpload(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	prepared, err := h.service.PrepareUpload(c.Request.Context(), authenticatedUser(c).ID, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusOK, prepared)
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
				"job": job, "error": apiError{Code: "queue_unavailable", Message: "The job is durable and will be dispatched when the queue is available."},
			})
			return
		}
		h.writeDocumentError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, job)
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
	if kind != "original" && kind != "thumbnail" && kind != "preview" {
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

func (h *DocumentHandler) writeDocumentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, documents.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Document not found.")
	case errors.Is(err, documents.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "You cannot modify this document.")
	case errors.Is(err, documents.ErrUploadTooLarge):
		writeError(c, http.StatusRequestEntityTooLarge, "upload_too_large", "The uploaded file exceeds the configured limit.")
	case errors.Is(err, documents.ErrInvalidUpload):
		writeError(c, http.StatusUnprocessableEntity, "invalid_upload", "Choose one supported document, or an ordered set of supported image pages.")
	default:
		writeError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed.")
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
