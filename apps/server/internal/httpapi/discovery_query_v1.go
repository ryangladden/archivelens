package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

type DiscoveryQueryV1Handler struct {
	store                           discoveryquery.Store
	queryEmbedder                   documents.QueryEmbedder
	emotions, themes, relationships map[string]bool
	assistedParser                  discoveryquery.AssistedProposalParser
	assistedLimiter                 *assistedSuggestionLimiter
	assistedNow                     func() time.Time
}

func NewDiscoveryQueryV1Handler(db *pgxpool.Pool, policy discoveryquery.Policy, embedders ...documents.QueryEmbedder) (*DiscoveryQueryV1Handler, error) {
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
	if len(embedders) > 1 {
		return nil, errors.New("invalid Discovery query embedding configuration")
	}
	h := &DiscoveryQueryV1Handler{store: discoveryquery.Store{DB: db, Policy: policy}, emotions: emotions, themes: themes, relationships: relations}
	if len(embedders) == 1 {
		h.queryEmbedder = embedders[0]
	}
	return h, nil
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
		"taxonomy_hash": jobs.ActiveClassificationTaxonomy().Hash,
		"feelings":      keys(h.emotions), "themes": keys(h.themes),
		"relationships": keys(h.relationships), "document_types": []string{"journal", "letter"},
		"assisted_entry_enabled": h.AssistedEntryEnabled(),
		"limits": gin.H{
			"max_names_per_role":           h.store.Policy.Limits.MaxNamesPerRole,
			"max_taxonomy_labels_per_kind": h.store.Policy.Limits.MaxAdjacentLabelsPerKind + 1,
		},
	})
}

func (h *DiscoveryQueryV1Handler) EnableAssistedEntry(parser discoveryquery.AssistedProposalParser) {
	if parser == nil {
		return
	}
	h.assistedParser = parser
	h.assistedLimiter = newAssistedSuggestionLimiter()
	h.assistedNow = time.Now
}

func (h *DiscoveryQueryV1Handler) AssistedEntryEnabled() bool {
	return h != nil && h.assistedParser != nil
}

func (h *DiscoveryQueryV1Handler) Suggestions(c *gin.Context) {
	if !h.AssistedEntryEnabled() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	data, err := io.ReadAll(c.Request.Body)
	query, parseErr := discoveryquery.ParseAssistedSuggestionRequest(data)
	if err != nil || parseErr != nil {
		writeValidationError(c, map[string]string{"body": "Enter a request of at most 200 characters."})
		return
	}
	user := authenticatedUser(c)
	release, err := h.assistedLimiter.acquire(user.ID)
	if err != nil {
		writeError(c, http.StatusTooManyRequests, "discovery_suggestions_limited", "Please wait before requesting more suggestions.")
		return
	}
	defer release()
	now := h.assistedNow
	if now == nil {
		now = time.Now
	}
	referenceDate := now().UTC().Format("2006-01-02")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 80*time.Second)
	defer cancel()
	worker, err := h.assistedParser.Propose(ctx, query, referenceDate)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			serverErrorEvent(c, http.StatusGatewayTimeout, "discovery_suggestions_timeout", err).Msg("criteria suggestion request exceeded its deadline")
			writeError(c, http.StatusGatewayTimeout, "discovery_suggestions_timeout", "Suggestions exceeded their time limit; your query and manual criteria are unchanged.")
			return
		}
		if errors.Is(err, discoveryquery.ErrInvalidAssistedProposal) {
			serverErrorEvent(c, http.StatusBadGateway, "discovery_suggestions_invalid", err).Msg("worker returned an invalid criteria proposal")
			writeError(c, http.StatusBadGateway, "discovery_suggestions_invalid", "Suggestions could not be validated; your query and manual criteria are unchanged.")
			return
		}
		serverErrorEvent(c, http.StatusServiceUnavailable, "discovery_suggestions_unavailable", err).Msg("criteria suggestion worker unavailable")
		writeError(c, http.StatusServiceUnavailable, "discovery_suggestions_unavailable", "Suggestions are unavailable; Manual Search remains available.")
		return
	}
	proposal, err := discoveryquery.TranslateAssistedProposal(query, referenceDate, worker,
		discoveryquery.AssistedTranslationOptions{Policy: h.store.Policy, Emotions: h.emotions, Themes: h.themes, Relationships: h.relationships})
	if err != nil {
		serverErrorEvent(c, http.StatusBadGateway, "discovery_suggestions_invalid", err).Msg("worker proposal failed Go validation")
		writeError(c, http.StatusBadGateway, "discovery_suggestions_invalid", "Suggestions could not be validated; your query and manual criteria are unchanged.")
		return
	}
	c.JSON(http.StatusOK, proposal)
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
	queryCtx, cancel := context.WithTimeout(c.Request.Context(), time.Duration(h.store.Policy.Limits.SQLQueryTimeoutMS)*time.Millisecond)
	defer cancel()
	var result discoveryquery.Result
	if request.Criteria.Context != "" {
		if h.queryEmbedder == nil {
			writeError(c, http.StatusServiceUnavailable, "discovery_query_context_unavailable", "Context evidence could not be checked.")
			return
		}
		profile, embedErr := h.queryEmbedder.EmbedQuery(queryCtx, request.Criteria.Context)
		if embedErr != nil {
			if errors.Is(queryCtx.Err(), context.DeadlineExceeded) {
				serverErrorEvent(c, http.StatusGatewayTimeout, "discovery_query_timeout", embedErr).Msg("context embedding exceeded the Discovery query deadline")
				writeError(c, http.StatusGatewayTimeout, "discovery_query_timeout", "The query exceeded its time limit; no results were returned.")
				return
			}
			writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_query_context_unavailable", "Context evidence could not be checked.", embedErr)
			return
		}
		contextEmbedding := discoveryquery.ContextEmbedding{ProviderType: profile.ProviderType, EmbeddingSpaceID: profile.EmbeddingSpaceID, Model: profile.Model, ModelVersion: profile.ModelVersion,
			ConfigurationVersion: profile.ConfigurationVersion, Dimensions: profile.Dimensions, Metric: profile.Metric, Vector: profile.Embedding}
		result, err = h.store.Search(queryCtx, authenticatedUser(c).ID, request, unserved, date, contextEmbedding)
	} else {
		result, err = h.store.Search(queryCtx, authenticatedUser(c).ID, request, unserved, date)
	}
	switch {
	case err == nil:
		c.JSON(http.StatusOK, result)
	case errors.Is(err, discoveryquery.ErrNoServiceableCriteria):
		setOutcomeCode(c, "discovery_query_unserviceable")
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": apiError{Code: "discovery_query_unserviceable", Message: "None of the selected criteria are supported by this version.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved})
	case errors.Is(err, discoveryquery.ErrCandidateLimit):
		setOutcomeCode(c, "discovery_query_limit")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "The eligible result set exceeds the configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "candidate_limited": true})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrPersonEvidenceLimit):
		setOutcomeCode(c, "discovery_query_limit")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "Person evidence exceeds the configured work limit; no results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "person_evidence_limited": true, "person_evidence_status": "unknown"})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrContextDocumentLimit), errors.Is(err, discoveryquery.ErrContextSegmentLimit):
		setOutcomeCode(c, "discovery_query_limit")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "Context evidence exceeds its configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "context_limited": true})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrContextProfileUnavailable), errors.Is(err, discoveryquery.ErrContextUnavailable):
		writeErrorWithCause(c, http.StatusServiceUnavailable, "discovery_query_context_unavailable", "Context evidence could not be checked against a compatible current profile.", err)
	case errors.Is(err, discoveryquery.ErrClassificationDocumentLimit), errors.Is(err, discoveryquery.ErrClassificationEvidenceLimit):
		setOutcomeCode(c, "discovery_query_limit")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_limit", Message: "Classification evidence exceeds the configured work limit; no top-20 results are available.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved, "classification_limited": true, "classification_status": "unknown"})
		c.JSON(http.StatusUnprocessableEntity, payload)
	case errors.Is(err, discoveryquery.ErrQueryTimeout):
		setOutcomeCode(c, "discovery_query_timeout")
		serverErrorEvent(c, http.StatusGatewayTimeout, "discovery_query_timeout", err).Msg("request exceeded the Discovery SQL deadline")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_timeout", Message: "The query exceeded its time limit; no results were returned. Narrow the criteria and try again.", RequestID: requestID(c)}, "effective_criteria": request.Criteria, "unserved_criteria": unserved})
		c.JSON(http.StatusGatewayTimeout, payload)
	default:
		setOutcomeCode(c, "discovery_query_unavailable")
		serverErrorEvent(c, http.StatusServiceUnavailable, "discovery_query_unavailable", err).Msg("request failed")
		payload := withQueryCoverage(request, result, gin.H{"error": apiError{Code: "discovery_query_unavailable", Message: "Discovery results could not be checked.", RequestID: requestID(c)}})
		c.JSON(http.StatusServiceUnavailable, payload)
	}
}

func queryTaxonomyCohort(request discoveryquery.Request, result discoveryquery.Result) *discoveryquery.TaxonomyCohort {
	criteria := request.Criteria
	if criteria.Feelings.Exact == "" && len(criteria.Feelings.ExactLabels) == 0 && len(criteria.Feelings.Adjacent) == 0 &&
		criteria.Themes.Exact == "" && len(criteria.Themes.ExactLabels) == 0 && len(criteria.Themes.Adjacent) == 0 {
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
func withQueryCoverage(request discoveryquery.Request, result discoveryquery.Result, payload gin.H) gin.H {
	withQueryTaxonomyCohort(request, result, payload)
	if request.Criteria.Context != "" {
		coverage := result.ContextCoverage
		if coverage == nil {
			coverage = &discoveryquery.ContextCoverage{ResultScope: discoveryquery.ContextResultScope}
		}
		payload["context_coverage"] = coverage
	}
	return payload
}
