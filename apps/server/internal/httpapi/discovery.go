package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

type discoveryInterpreter interface {
	Interpret(context.Context, uuid.UUID, string) (discovery.Result, error)
	ReviewDate(context.Context, uuid.UUID, discovery.DateReviewRequest) (discovery.DateReviewResult, error)
	ReviewDateBounds(context.Context, uuid.UUID, discovery.DateBoundsReviewRequest) (discovery.DateBoundsReviewResult, error)
	ReviewCriteria(context.Context, uuid.UUID, discovery.CriteriaReviewRequest) (discovery.CriteriaReviewResult, error)
	ReviewPerson(context.Context, uuid.UUID, discovery.PersonReviewRequest) (discovery.PersonReviewResult, error)
	ReviewTaxonomy(context.Context, uuid.UUID, discovery.TaxonomyReviewRequest) (discovery.TaxonomyReviewResult, error)
	ReviewRelationship(context.Context, uuid.UUID, discovery.RelationshipReviewRequest) (discovery.RelationshipReviewResult, error)
	ReviewMedium(context.Context, uuid.UUID, discovery.MediumReviewRequest) (discovery.MediumReviewResult, error)
	AssembleReview(context.Context, uuid.UUID, discovery.AssemblyRequest) (discovery.AssemblyResult, error)
	SaveAssembly(context.Context, uuid.UUID, discovery.AssemblyRequest) (discovery.SavedAssembly, error)
	OpenAssembly(context.Context, uuid.UUID, uuid.UUID) (discovery.OpenedAssembly, error)
	DeleteAssembly(context.Context, uuid.UUID, uuid.UUID) error
	ListAssemblies(context.Context, uuid.UUID, string, int) (discovery.AssemblyDraftPage, error)
	TaxonomyOptions(context.Context) (discovery.TaxonomyOptions, error)
}

type DiscoveryHandler struct {
	service      discoveryInterpreter
	planner      discoveryPlanService
	planPeople   discovery.AutomaticPeopleStore
	personSearch *discovery.PostgresPersonFirstPage
}

// Status is registered only when the operator enabled the guarded Phase 1
// preview. It exposes no archive contents or search authorization.
func (h *DiscoveryHandler) Status(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"preview_enabled": true, "plan_diagnostics_enabled": h.PlanDiagnosticsEnabled(), "search_ready": false, "person_search_enabled": h.personSearch != nil})
}

func NewDiscoveryHandler(service discoveryInterpreter) *DiscoveryHandler {
	return &DiscoveryHandler{service: service}
}

func (h *DiscoveryHandler) EnablePersonSearch(reader discovery.PostgresPersonFirstPage) {
	h.personSearch = &reader
}
func (h *DiscoveryHandler) PersonSearchEnabled() bool { return h.personSearch != nil }

// TaxonomyOptions exposes only deployed label names, not model decisions or
// document classifications; it is protected by the preview gate and session.
func (h *DiscoveryHandler) TaxonomyOptions(c *gin.Context) {
	options, err := h.service.TaxonomyOptions(c.Request.Context())
	if err != nil {
		writeInternalError(c, err, "Discovery taxonomy options could not be loaded.")
		return
	}
	c.JSON(http.StatusOK, options)
}

// ReviewDate is a gated, review-only action. A selected date is never a
// validated search filter; expired UTC references require a fresh preview.
func (h *DiscoveryHandler) ReviewDate(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery date review is invalid."})
		return
	}
	input, err := discovery.ParseDateReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery date review is invalid."})
		return
	}
	result, err := h.service.ReviewDate(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_date_review_expired",
			"Refresh the Discovery interpretation before reviewing this date.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidDateReview) {
		writeValidationError(c, map[string]string{"body": "Discovery date review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery date review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewDateBounds validates explicit, review-only calendar bounds and a
// hard/soft choice without claiming they match any document.
func (h *DiscoveryHandler) ReviewDateBounds(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery date bounds review is invalid."})
		return
	}
	input, err := discovery.ParseDateBoundsReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery date bounds review is invalid."})
		return
	}
	result, err := h.service.ReviewDateBounds(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_date_bounds_review_expired",
			"Refresh the Discovery interpretation before reviewing date bounds.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidDateBoundsReview) {
		writeValidationError(c, map[string]string{"body": "Discovery date bounds review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery date bounds review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewCriteria accepts only explicit user-owned type and residual-context
// edits. It is stateless, never calls a model and never authorizes search.
func (h *DiscoveryHandler) ReviewCriteria(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery criteria review is invalid."})
		return
	}
	input, err := discovery.ParseCriteriaReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery criteria review is invalid."})
		return
	}
	result, err := h.service.ReviewCriteria(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_criteria_review_expired",
			"Refresh the Discovery interpretation before reviewing criteria.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidCriteriaReview) {
		writeValidationError(c, map[string]string{"body": "Discovery criteria review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery criteria review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewPerson rechecks a user's explicit selection against current Person
// permissions. It is stateless and cannot create relationships or search grants.
func (h *DiscoveryHandler) ReviewPerson(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery Person review is invalid."})
		return
	}
	input, err := discovery.ParsePersonReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery Person review is invalid."})
		return
	}
	result, err := h.service.ReviewPerson(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_person_review_expired",
			"Refresh the Discovery interpretation before reviewing a Person.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidPersonReview) {
		writeValidationError(c, map[string]string{"body": "Discovery Person review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery Person review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewTaxonomy checks a user-selected label against deployed catalogs;
// it does not infer intent, classify documents or grant search access.
func (h *DiscoveryHandler) ReviewTaxonomy(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery taxonomy review is invalid."})
		return
	}
	input, err := discovery.ParseTaxonomyReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery taxonomy review is invalid."})
		return
	}
	result, err := h.service.ReviewTaxonomy(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_taxonomy_review_expired",
			"Refresh the Discovery interpretation before reviewing a label.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidTaxonomyReview) {
		writeValidationError(c, map[string]string{"body": "Discovery taxonomy review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery taxonomy review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewRelationship accepts an explicit user-owned relationship term and
// direction; it never proves or persists a relationship edge.
func (h *DiscoveryHandler) ReviewRelationship(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery relationship review is invalid."})
		return
	}
	input, err := discovery.ParseRelationshipReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery relationship review is invalid."})
		return
	}
	result, err := h.service.ReviewRelationship(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_relationship_review_expired",
			"Refresh the Discovery interpretation before reviewing a relationship.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidRelationshipReview) {
		writeValidationError(c, map[string]string{"body": "Discovery relationship review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery relationship review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// ReviewMedium records a user's explicit medium-versus-topic correction;
// unsupported media cannot be whitelisted or searched through this route.
func (h *DiscoveryHandler) ReviewMedium(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery medium review is invalid."})
		return
	}
	input, err := discovery.ParseMediumReviewRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery medium review is invalid."})
		return
	}
	result, err := h.service.ReviewMedium(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_medium_review_expired",
			"Refresh the Discovery interpretation before reviewing a medium.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidMediumReview) {
		writeValidationError(c, map[string]string{"body": "Discovery medium review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery medium review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// AssembleReview checks the full user-owned inventory and current Person
// permissions. It cannot persist, retrieve or authorize a search.
func (h *DiscoveryHandler) AssembleReview(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12288)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery assembled review is invalid."})
		return
	}
	input, err := discovery.ParseAssemblyRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery assembled review is invalid."})
		return
	}
	result, err := h.service.AssembleReview(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_assembly_expired",
			"Refresh the Discovery interpretation before assembling review.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidAssembly) {
		writeValidationError(c, map[string]string{"body": "Discovery assembled review is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery assembled review could not be completed.")
		return
	}
	c.JSON(http.StatusOK, result)
}

// SaveAssembly stores private user-owned review input, not search results.
func (h *DiscoveryHandler) SaveAssembly(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12288)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery review draft is invalid."})
		return
	}
	input, err := discovery.ParseAssemblyRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery review draft is invalid."})
		return
	}
	result, err := h.service.SaveAssembly(c.Request.Context(), authenticatedUser(c).ID, input)
	if errors.Is(err, discovery.ErrStaleDateReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_assembly_expired", "Refresh the Discovery interpretation before saving review.", err)
		return
	}
	if errors.Is(err, discovery.ErrInvalidAssembly) {
		writeValidationError(c, map[string]string{"body": "Discovery review draft is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery review draft could not be saved.")
		return
	}
	c.JSON(http.StatusCreated, result)
}

// ListAssemblies returns only opaque IDs and creation times, never stored
// queries, Person names, IDs or model output. Opens revalidate independently.
func (h *DiscoveryHandler) ListAssemblies(c *gin.Context) {
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		writeValidationError(c, map[string]string{"query": "Discovery review page is invalid."})
		return
	}
	cursor, limit, err := discovery.ParseAssemblyDraftPageQuery(values)
	if err != nil {
		writeValidationError(c, map[string]string{"query": "Discovery review page is invalid."})
		return
	}
	page, err := h.service.ListAssemblies(c.Request.Context(), authenticatedUser(c).ID, cursor, limit)
	if errors.Is(err, discovery.ErrInvalidAssemblyDraftPage) {
		writeValidationError(c, map[string]string{"query": "Discovery review page is invalid."})
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery review drafts could not be listed.")
		return
	}
	c.JSON(http.StatusOK, page)
}

func discoveryDraftID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	return id, err == nil && id != uuid.Nil && id.String() == c.Param("id")
}

// OpenAssembly scopes the draft by user and rechecks current Person access
// *before* returning stored query text, aliases or selected IDs.
func (h *DiscoveryHandler) OpenAssembly(c *gin.Context) {
	id, valid := discoveryDraftID(c)
	if !valid {
		writeError(c, http.StatusNotFound, "discovery_review_not_found", "Discovery review draft not found.")
		return
	}
	result, err := h.service.OpenAssembly(c.Request.Context(), authenticatedUser(c).ID, id)
	if errors.Is(err, discovery.ErrAssemblyDraftNotFound) {
		writeErrorWithCause(c, http.StatusNotFound, "discovery_review_not_found", "Discovery review draft not found.", err)
		return
	}
	if errors.Is(err, discovery.ErrAssemblyDraftRequiresReview) {
		writeErrorWithCause(c, http.StatusConflict, "discovery_review_requires_refresh", "Discovery review draft needs fresh review.", err)
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery review draft could not be opened.")
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *DiscoveryHandler) DeleteAssembly(c *gin.Context) {
	id, valid := discoveryDraftID(c)
	if !valid {
		writeError(c, http.StatusNotFound, "discovery_review_not_found", "Discovery review draft not found.")
		return
	}
	err := h.service.DeleteAssembly(c.Request.Context(), authenticatedUser(c).ID, id)
	if errors.Is(err, discovery.ErrAssemblyDraftNotFound) {
		writeErrorWithCause(c, http.StatusNotFound, "discovery_review_not_found", "Discovery review draft not found.", err)
		return
	}
	if err != nil {
		writeInternalError(c, err, "Discovery review draft could not be deleted.")
		return
	}
	c.Status(http.StatusNoContent)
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
	query, err := discovery.ParseInterpretRequest(data)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Discovery query is invalid."})
		return
	}
	result, err := h.service.Interpret(c.Request.Context(), authenticatedUser(c).ID, query)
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
