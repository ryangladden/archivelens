package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

type DiscoveryQueryV1Handler struct {
	store                           discoveryquery.Store
	emotions, themes, relationships map[string]bool
}

func NewDiscoveryQueryV1Handler(db *pgxpool.Pool, policy discoveryquery.Policy) (*DiscoveryQueryV1Handler, error) {
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return nil, err
	}
	relations := map[string]bool{}
	for _, v := range persons.SupportedRelationshipTerms() {
		relations[v] = true
	}
	return &DiscoveryQueryV1Handler{store: discoveryquery.Store{DB: db, Policy: policy}, emotions: emotions, themes: themes, relationships: relations}, nil
}
func (h *DiscoveryQueryV1Handler) Search(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	request, unserved, date, err := discoveryquery.ParseRequest(data, h.store.Policy, h.emotions, h.themes, h.relationships)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	result, err := h.store.Search(c.Request.Context(), authenticatedUser(c).ID, request, unserved, date)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, result)
	case errors.Is(err, discoveryquery.ErrNoServiceableCriteria):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": apiError{Code: "discovery_query_unserviceable", Message: "None of the selected criteria are supported by this version.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved})
	case errors.Is(err, discoveryquery.ErrCandidateLimit):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "The eligible result set exceeds the configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "candidate_limited": true})
	default:
		writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_query_unavailable", "Discovery results could not be checked.", err)
	}
}
