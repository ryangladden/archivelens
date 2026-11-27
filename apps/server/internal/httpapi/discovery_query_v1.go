package httpapi

import (
	"errors"
	"io"
	"net/http"
	"sort"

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
func (h *DiscoveryQueryV1Handler) Options(c *gin.Context) {
	keys := func(values map[string]bool) []string {
		out := make([]string, 0, len(values))
		for value := range values {
			out = append(out, value)
		}
		sort.Strings(out)
		return out
	}
	c.JSON(http.StatusOK, gin.H{
		"feelings": keys(h.emotions), "themes": keys(h.themes),
		"relationships": keys(h.relationships), "document_types": []string{"journal", "letter"},
	})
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
		payload := withQueryTaxonomyCohort(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "The eligible result set exceeds the configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "candidate_limited": true})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrPersonEvidenceLimit):
		payload := withQueryTaxonomyCohort(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "Person evidence exceeds the configured work limit; no results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "person_evidence_limited": true, "person_evidence_status": "unknown"})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrClassificationDocumentLimit), errors.Is(err, discoveryquery.ErrClassificationEvidenceLimit):
		payload := withQueryTaxonomyCohort(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "Classification evidence exceeds the configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "classification_limited": true, "classification_status": "unknown"})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrQueryTimeout):
		serverErrorEvent(c, http.StatusGatewayTimeout, "discovery_query_timeout", err).Msg("request exceeded the Discovery SQL deadline")
		payload := withQueryTaxonomyCohort(request, result, gin.H{"error": apiError{Code: "discovery_query_timeout", Message: "The query exceeded its database time limit; no results were returned. Narrow the criteria and try again.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved})
		c.JSON(http.StatusGatewayTimeout, payload)
	default:
		if cohort := queryTaxonomyCohort(request, result); cohort != nil {
			serverErrorEvent(c, http.StatusServiceUnavailable, "discovery_query_unavailable", err).Msg("request failed")
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": apiError{Code: "discovery_query_unavailable", Message: "Discovery results could not be checked.", RequestID: requestID(c)}, "taxonomy_cohort": cohort})
			return
		}
		writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_query_unavailable", "Discovery results could not be checked.", err)
	}
}

func queryTaxonomyCohort(request discoveryquery.Request, result discoveryquery.Result) *discoveryquery.TaxonomyCohort {
	criteria := request.Criteria
	if criteria.Feelings.Exact == "" && len(criteria.Feelings.Adjacent) == 0 && criteria.Themes.Exact == "" && len(criteria.Themes.Adjacent) == 0 {
		return nil
	}
	if result.TaxonomyCohort != nil {
		return result.TaxonomyCohort
	}
	return &discoveryquery.TaxonomyCohort{ResultScope: discoveryquery.TaxonomyCohortResultScope}
}

func withQueryTaxonomyCohort(request discoveryquery.Request, result discoveryquery.Result, payload gin.H) gin.H {
	if cohort := queryTaxonomyCohort(request, result); cohort != nil {
		payload["taxonomy_cohort"] = cohort
	}
	return payload
}
