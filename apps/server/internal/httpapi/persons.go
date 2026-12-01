package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PersonHandler struct {
	service         *persons.Service
	portraitReports portraitReports
}

func NewPersonHandler(service *persons.Service) *PersonHandler {
	return &PersonHandler{service: service}
}

type personInput struct {
	FirstName         string  `json:"first_name" binding:"required"`
	LastName          string  `json:"last_name"`
	DateOfBirth       *string `json:"date_of_birth"`
	DateOfDeath       *string `json:"date_of_death"`
	PortraitFilename  string  `json:"portrait_filename"`
	PortraitMIMEType  string  `json:"portrait_mime_type"`
	Gender            string  `json:"gender"`
	RelationshipToYou string  `json:"relationship_to_you"`
}

func (h *PersonHandler) Create(c *gin.Context) {
	var input personInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Person details are required."})
		return
	}
	parsed, ok := parsePersonInput(c, input)
	if !ok {
		return
	}
	person, err := h.service.Create(c.Request.Context(), authenticatedUser(c).ID, parsed)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, person)
}

func (h *PersonHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), authenticatedUser(c).ID, c.Query("q"), queryInt(c, "page", 1), queryInt(c, "limit", 20))
	if err != nil {
		writeInternalError(c, err, "Persons could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *PersonHandler) Get(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	person, err := h.service.Get(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) Update(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	var input personInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Person details are invalid."})
		return
	}
	parsed, ok := parsePersonInput(c, input)
	if !ok {
		return
	}
	person, err := h.service.Update(c.Request.Context(), authenticatedUser(c).ID, personID, parsed)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) SetSelf(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	person, err := h.service.SetSelf(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) ClearSelf(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	person, err := h.service.ClearSelf(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) SetRelationshipToYou(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	var input struct {
		Relationship *string `json:"relationship_to_you" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.Relationship == nil {
		writeValidationError(c, map[string]string{"relationship_to_you": "Choose a supported relationship or clear it."})
		return
	}
	person, err := h.service.SetRelationshipToYou(c.Request.Context(), authenticatedUser(c).ID, personID, *input.Relationship)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) Delete(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), authenticatedUser(c).ID, personID); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PersonHandler) PreparePortrait(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	url, thumbnailURL, expiresAt, err := h.service.PreparePortrait(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writePortraitError(c, personID, err)
		return
	}
	person, err := h.service.Get(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		if errors.Is(err, persons.ErrNotFound) || errors.Is(err, persons.ErrForbidden) {
			h.writeError(c, err)
		} else {
			h.writePortraitError(c, personID, &persons.PortraitFailure{Operation: "load_prepared_portrait", Category: "database_unavailable", Err: diagnostics.At(err)})
		}
		return
	}
	attemptID := h.portraitReports.prepare(authenticatedUser(c).ID, personID, expiresAt)
	c.JSON(http.StatusOK, gin.H{"method": "PUT", "url": url, "thumbnail_url": thumbnailURL, "expires_at": expiresAt, "headers": gin.H{"Content-Type": person.PortraitMIMEType}, "upload_attempt_id": attemptID})
}

func (h *PersonHandler) CancelPortrait(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	person, err := h.service.CancelPortrait(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, person)
}

func (h *PersonHandler) CompletePortrait(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	if err := h.service.CompletePortrait(c.Request.Context(), authenticatedUser(c).ID, personID); err != nil {
		h.writePortraitError(c, personID, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PersonHandler) Portrait(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	url, expiresAt, err := h.service.PortraitURL(c.Request.Context(), authenticatedUser(c).ID, personID, c.Query("size") == "thumbnail")
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": url, "expires_at": expiresAt})
}

func (h *PersonHandler) AssociateDocument(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	var input struct {
		Role string `json:"role" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"role": "Role must be author or mention."})
		return
	}
	if err := h.service.AssociateDocument(c.Request.Context(), authenticatedUser(c).ID, personID, documentID, input.Role); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PersonHandler) RemoveDocument(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	if err := h.service.RemoveDocument(c.Request.Context(), authenticatedUser(c).ID, personID, documentID); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PersonHandler) ListDocuments(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	items, err := h.service.ListDocuments(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *PersonHandler) ListRelationships(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	items, err := h.service.ListRelationships(c.Request.Context(), authenticatedUser(c).ID, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *PersonHandler) CreateRelationship(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	var input struct {
		RelatedPersonID string `json:"related_person_id" binding:"required"`
		Relationship    string `json:"relationship" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "A related Person and relationship are required."})
		return
	}
	relatedID, err := uuid.Parse(input.RelatedPersonID)
	if err != nil {
		writeValidationError(c, map[string]string{"related_person_id": "Select a valid Person."})
		return
	}
	if err = h.service.CreateRelationship(c.Request.Context(), authenticatedUser(c).ID, personID, relatedID, input.Relationship); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *PersonHandler) DeleteRelationship(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	relationshipID, ok := pathUUID(c, "relationship_id")
	if !ok {
		return
	}
	if err := h.service.DeleteRelationship(c.Request.Context(), authenticatedUser(c).ID, personID, relationshipID); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func parsePersonInput(c *gin.Context, input personInput) (persons.Input, bool) {
	birth, ok := parseOptionalDate(c, "date_of_birth", input.DateOfBirth)
	if !ok {
		return persons.Input{}, false
	}
	death, ok := parseOptionalDate(c, "date_of_death", input.DateOfDeath)
	if !ok {
		return persons.Input{}, false
	}
	return persons.Input{FirstName: input.FirstName, LastName: input.LastName, DateOfBirth: birth, DateOfDeath: death, PortraitFilename: input.PortraitFilename, PortraitMIMEType: input.PortraitMIMEType, Gender: input.Gender, RelationshipToYou: input.RelationshipToYou}, true
}
func parseOptionalDate(c *gin.Context, field string, value *string) (*time.Time, bool) {
	if value == nil || *value == "" {
		return nil, true
	}
	parsed, err := time.Parse("2006-01-02", *value)
	if err != nil {
		writeValidationError(c, map[string]string{field: "Use YYYY-MM-DD format."})
		return nil, false
	}
	return &parsed, true
}
func (h *PersonHandler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, persons.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "Person not found.")
	case errors.Is(err, persons.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "You cannot modify this Person or Document.")
	case errors.Is(err, persons.ErrInvalid):
		writeError(c, http.StatusUnprocessableEntity, "invalid_person", "Person details are invalid.")
	case errors.Is(err, persons.ErrInvalidPortrait):
		writeError(c, http.StatusUnprocessableEntity, "invalid_portrait", "Choose a matching PNG or JPEG portrait.")
	case errors.Is(err, persons.ErrPortraitTooLarge):
		writeError(c, http.StatusRequestEntityTooLarge, "portrait_too_large", "The portrait exceeds the configured upload limit.")
	default:
		writeInternalError(c, err, "The request could not be completed.")
	}
}
