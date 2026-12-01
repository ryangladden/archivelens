package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type OllamaAdmission interface {
	Acquire(context.Context, uuid.UUID) (bool, error)
	Renew(context.Context, uuid.UUID) (bool, error)
	Release(context.Context, uuid.UUID) error
}

// Admission belongs to the internal worker API, not the public job endpoints.
func (h *InternalJobHandler) SetOllamaAdmission(admission OllamaAdmission) {
	h.admission = admission
}

func (h *InternalJobHandler) OllamaAdmission(c *gin.Context) {
	var input struct {
		Owner uuid.UUID `json:"owner" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.Owner == uuid.Nil {
		writeValidationError(c, map[string]string{"owner": "A nonzero owner UUID is required."})
		return
	}
	if h.admission == nil {
		setOutcomeCode(c, "ollama_admission_unavailable")
		serverErrorEvent(c, http.StatusServiceUnavailable, "ollama_admission_unavailable", nil).Msg("Ollama admission unavailable")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Ollama admission is unavailable"})
		return
	}
	var acquired bool
	var err error
	switch c.Param("action") {
	case "acquire":
		acquired, err = h.admission.Acquire(c.Request.Context(), input.Owner)
	case "renew":
		acquired, err = h.admission.Renew(c.Request.Context(), input.Owner)
	case "release":
		err = h.admission.Release(c.Request.Context(), input.Owner)
	default:
		c.Status(http.StatusNotFound)
		return
	}
	if err != nil {
		setOutcomeCode(c, "ollama_admission_unavailable")
		serverErrorEvent(c, http.StatusServiceUnavailable, "ollama_admission_unavailable", diagnostics.At(err)).Msg("Ollama admission unavailable")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Ollama admission is unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"acquired": acquired})
}
