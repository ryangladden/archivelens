package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func (h *DiscoveryHandler) PersonSearch(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12288)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Invalid reviewed search request."})
		return
	}
	input, err := discovery.ParseAssemblyRequest(body)
	if err != nil {
		writeValidationError(c, map[string]string{"body": "Invalid reviewed search request."})
		return
	}
	page, err := h.personSearch.Search(c.Request.Context(), authenticatedUser(c).ID, input)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, page)
	default:
		writePersonSearchFailure(c, err)
	}
}

func writePersonSearchFailure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, discovery.ErrPersonSearchUnsupported):
		writeErrorWithCause(c, http.StatusUnprocessableEntity, "unsupported_person_search", "Choose one reviewed author or mentioned Person, optionally with one exact emotion or theme; no other criteria are supported.", err)
	case errors.Is(err, discovery.ErrPersonSearchScopeChanged):
		writeErrorWithCause(c, http.StatusConflict, "person_scope_changed", "Person access or selected name changed. Review your choice again.", err)
	case errors.Is(err, discovery.ErrPersonSearchLimit):
		writePersonSearchConflict(c, "person_search_limit", "This search exceeds the first-page work bound. No partial results were returned.", "work_bound", err)
	case errors.Is(err, discovery.ErrStructuredEvidenceChanged):
		reason := "evidence_changed"
		if errors.Is(err, discovery.ErrPersonClassificationEvidence) {
			reason = "classification_incomplete"
		} else if errors.Is(err, discovery.ErrPersonPassageEvidence) {
			reason = "passage_incomplete"
		}
		writePersonSearchConflict(c, "person_evidence_changed", "Current evidence changed or is incomplete. Review and try again.", reason, err)
	case errors.Is(err, discovery.ErrAutomaticCriteriaUnserved):
		writePersonSearchConflict(c, "person_search_limit", "This search exceeds the first-page work bound. No partial results were returned.", "work_bound", err)
	default:
		writeErrorWithCause(c, http.StatusServiceUnavailable, "person_search_unavailable", "Current Person results could not be checked. Try again later.", err)
	}
}

// Log only fixed categories and the request ID; never log the reviewed input,
// error text, document identifiers, excerpts, or pre-signed source URLs.
func writePersonSearchConflict(c *gin.Context, code, message, reason string, cause error) {
	// A fixed subreason lets operators distinguish unavailable current runs from
	// unknown classification, inconsistent rows, and selected-label support.
	detail := ""
	switch {
	case errors.Is(cause, discovery.ErrPersonRankUnavailable):
		detail = "current_run_unavailable"
	case errors.Is(cause, discovery.ErrPersonRankUnknown):
		detail = "classification_status_unknown"
	case errors.Is(cause, discovery.ErrPersonRankCountMismatch):
		detail = "expected_count_mismatch"
	case errors.Is(cause, discovery.ErrPersonRankRowsInvalid):
		detail = "classification_rows_invalid"
	case errors.Is(cause, discovery.ErrPersonLabelSupportUnavailable):
		detail = "selected_label_support_unavailable"
	}
	event := log.Warn().Str("request_id", requestID(c)).Str("code_location", "httpapi/person_search.go").
		Str("code", code).Str("reason", reason).Int("status", http.StatusConflict)
	if detail != "" {
		event = event.Str("detail", detail)
	}
	event.Msg("Person search refused")
	writeErrorWithCause(c, http.StatusConflict, code, message, cause)
}
