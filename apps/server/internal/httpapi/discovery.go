package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type discoveryInterpreter interface {
	Interpret(context.Context, uuid.UUID, string) (discovery.Result, error)
}

type DiscoveryHandler struct{ service discoveryInterpreter }

func NewDiscoveryHandler(service discoveryInterpreter) *DiscoveryHandler {
	return &DiscoveryHandler{service: service}
}

// Interpret is an opt-in, interpretation-only preview: it never retrieves
// documents or relationships. The route is not registered by default.
func (h *DiscoveryHandler) Interpret(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var input struct {
		Query string `json:"query"`
	}
	if err = decoder.Decode(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	result, err := h.service.Interpret(c.Request.Context(), authenticatedUser(c).ID, input.Query)
	if errors.Is(err, discovery.ErrInvalidQuery) {
		writeValidationError(c, map[string]string{"query": "Enter a query of 1 to 200 characters."})
		return
	}
	if errors.Is(err, discovery.ErrWorkerUnavailable) {
		writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_interpretation_unavailable", "Discovery interpretation is temporarily unavailable.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidInterpretation) {
		writeErrorWithCause(c, http.StatusBadGateway, "invalid_discovery_interpretation", "Discovery interpretation could not be validated.", err)
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery interpretation could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}
