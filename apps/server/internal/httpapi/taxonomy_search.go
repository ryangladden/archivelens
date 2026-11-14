package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type taxonomySearchService interface {
	SearchExactTaxonomy(ctx context.Context, owner uuid.UUID, theme, emotion string, pageSize int) (discovery.TaxonomySearchPage, error)
	ContinueExactTaxonomy(ctx context.Context, owner uuid.UUID, ticket string) (discovery.TaxonomySearchPage, error)
}

type TaxonomySearchHandler struct{ service taxonomySearchService }

func NewTaxonomySearchHandler(service taxonomySearchService) *TaxonomySearchHandler {
	return &TaxonomySearchHandler{service: service}
}

type taxonomySearchInput struct {
	Theme    string `json:"theme"`
	Emotion  string `json:"emotion"`
	PageSize *int   `json:"page_size"`
	Cursor   string `json:"cursor"`
}

func parseTaxonomySearch(body []byte) (taxonomySearchInput, error) {
	var input taxonomySearchInput
	// Reject duplicate, null and unknown fields before Go zero-value decoding.
	fields := json.NewDecoder(bytes.NewReader(body))
	start, err := fields.Token()
	if err != nil || start != json.Delim('{') {
		return input, discovery.ErrTaxonomyUnsupported
	}
	seen := map[string]bool{}
	for fields.More() {
		field, err := fields.Token()
		if err != nil {
			return input, discovery.ErrTaxonomyUnsupported
		}
		name, ok := field.(string)
		if !ok || seen[name] {
			return input, discovery.ErrTaxonomyUnsupported
		}
		seen[name] = true
		var value json.RawMessage
		if err := fields.Decode(&value); err != nil || len(value) == 0 {
			return input, discovery.ErrTaxonomyUnsupported
		}
		switch name {
		case "theme", "emotion", "cursor":
			if value[0] != '"' {
				return input, discovery.ErrTaxonomyUnsupported
			}
		case "page_size":
			if value[0] < '0' || value[0] > '9' {
				return input, discovery.ErrTaxonomyUnsupported
			}
		default:
			return input, discovery.ErrTaxonomyUnsupported
		}
	}
	if _, err := fields.Token(); err != nil {
		return input, discovery.ErrTaxonomyUnsupported
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return input, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return input, errors.New("trailing input")
	}
	if seen["theme"] && input.Theme == "" || seen["emotion"] && input.Emotion == "" {
		return input, discovery.ErrTaxonomyUnsupported
	}
	if seen["cursor"] && input.Cursor == "" {
		return input, discovery.ErrTaxonomyUnsupported
	}
	if input.Cursor != "" {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(input.Cursor)
		if err != nil || len(input.Cursor) != 43 || len(raw) != 32 || seen["theme"] || seen["emotion"] || seen["page_size"] {
			return input, discovery.ErrTaxonomyUnsupported
		}
	} else if input.Theme == "" && input.Emotion == "" || input.PageSize != nil && (*input.PageSize < 1 || *input.PageSize > discovery.MaxResultPageSize) {
		return input, discovery.ErrTaxonomyUnsupported
	}
	return input, nil
}
func (h *TaxonomySearchHandler) Options(c *gin.Context) {
	options, err := (discovery.Service{}).TaxonomyOptions(c.Request.Context())
	if err != nil {
		writeInternalError(c, err, "Taxonomy labels are unavailable.")
		return
	}
	c.JSON(http.StatusOK, options)
}
func (h *TaxonomySearchHandler) Search(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Invalid taxonomy search request."})
		return
	}
	input, err := parseTaxonomySearch(body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Choose one supported theme and/or emotion, or provide only a cursor."})
		return
	}
	if h == nil || h.service == nil {
		writeInternalError(c, errors.New("taxonomy search not configured"), "Taxonomy search is unavailable.")
		return
	}
	owner := authenticatedUser(c).ID
	var page discovery.TaxonomySearchPage
	if input.Cursor != "" {
		page, err = h.service.ContinueExactTaxonomy(c.Request.Context(), owner, input.Cursor)
	} else {
		size := 10
		if input.PageSize != nil {
			size = *input.PageSize
		}
		page, err = h.service.SearchExactTaxonomy(c.Request.Context(), owner, input.Theme, input.Emotion, size)
	}
	switch {
	case err == nil:
		c.JSON(http.StatusOK, page)
	case errors.Is(err, discovery.ErrTaxonomyUnsupported), errors.Is(err, discovery.ErrInvalidCandidate):
		writeErrorWithCause(c, http.StatusUnprocessableEntity, "unsupported_taxonomy", "Choose a deployed theme or emotion label; other criteria are not supported.", err)
	case errors.Is(err, discovery.ErrAutomaticCriteriaUnserved), errors.Is(err, discovery.ErrTaxonomyWorkLimit):
		writeErrorWithCause(c, http.StatusConflict, "taxonomy_work_limit", "This bounded search could not be completed; narrow the request or try later.", err)
	case errors.Is(err, discovery.ErrAutomaticWindowInvalid):
		writeErrorWithCause(c, http.StatusGone, "taxonomy_cursor_unavailable", "This cursor is unavailable. Start a new search.", err)
	case errors.Is(err, discovery.ErrStructuredEvidenceChanged):
		writeErrorWithCause(c, http.StatusConflict, "taxonomy_restart", "Evidence changed. Start a new search.", err)
	default:
		writeErrorWithCause(c, http.StatusServiceUnavailable, "taxonomy_evidence_unavailable", "Current taxonomy evidence could not be checked. Try again later.", err)
	}
}
