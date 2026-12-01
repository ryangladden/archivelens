package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

// Ephemeral evidence that preparation succeeded for this editor and these pages.
// It does not attest that a browser PUT reached object storage. No URL is kept.
type uploadTicket struct {
	user, document       uuid.UUID
	expires              time.Time
	pages                map[int]bool // false until reported; one observation per page
	confirmationReported bool
	reports              int
}

type uploadReports struct {
	mu      sync.Mutex
	tickets map[uuid.UUID]*uploadTicket
	window  time.Time
	count   int
}

func (r *uploadReports) prepare(user, document uuid.UUID, prepared documents.PreparedUpload) uuid.UUID {
	now := time.Now()
	expiry := now.Add(15 * time.Minute)
	if !prepared.ExpiresAt.IsZero() && prepared.ExpiresAt.Before(expiry) {
		expiry = prepared.ExpiresAt
	}
	pages := make(map[int]bool, len(prepared.Items))
	for _, item := range prepared.Items {
		pages[item.PageNumber] = false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tickets == nil {
		r.tickets = make(map[uuid.UUID]*uploadTicket)
	}
	for id, ticket := range r.tickets {
		if !ticket.expires.After(now) {
			delete(r.tickets, id)
		}
	}
	// Limit memory even under repeated preparation. Eviction only loses a best-effort
	// diagnostic; it never changes an upload, presign, or durable job.
	if len(r.tickets) >= 2048 {
		var oldest uuid.UUID
		var when time.Time
		for id, ticket := range r.tickets {
			if oldest == uuid.Nil || ticket.expires.Before(when) {
				oldest, when = id, ticket.expires
			}
		}
		delete(r.tickets, oldest)
	}
	id := uuid.New()
	r.tickets[id] = &uploadTicket{user: user, document: document, expires: expiry, pages: pages}
	return id
}

// consume enforces a global rate bound plus per-attempt and per-page deduplication.
func (r *uploadReports) consume(user, document, id uuid.UUID, page *int, category string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	ticket := r.tickets[id]
	if ticket == nil || ticket.user != user || ticket.document != document || !ticket.expires.After(now) {
		return http.StatusNotFound
	}
	if r.window.IsZero() || now.Sub(r.window) >= time.Minute {
		r.window, r.count = now, 0
	}
	if r.count >= 120 || ticket.reports >= 4 {
		return http.StatusTooManyRequests
	}
	if category == "confirmation_unknown" {
		if ticket.confirmationReported {
			return http.StatusConflict
		}
		ticket.confirmationReported = true
	} else {
		if page == nil {
			return http.StatusBadRequest
		}
		reported, ok := ticket.pages[*page]
		if !ok {
			return http.StatusBadRequest
		}
		if reported {
			return http.StatusConflict
		}
		ticket.pages[*page] = true
	}
	ticket.reports++
	r.count++
	return http.StatusNoContent
}

// ReportUploadFailure records a *browser observation*, never a server assertion
// about whether an object exists or whether upload confirmation committed.
func (h *DocumentHandler) ReportUploadFailure(c *gin.Context) {
	documentID, ok := pathUUID(c, "document_id")
	if !ok {
		return
	}
	// Establish visibility and current edit permission before inspecting the
	// report body, upload phase, or ticket. Unauthorized callers see the same
	// result even for malformed or unknown tickets.
	actor := authenticatedUser(c).ID
	document, err := h.service.Get(c.Request.Context(), actor, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	allowed, err := h.service.CanReportUpload(c.Request.Context(), actor, documentID)
	if err != nil {
		h.writeDocumentError(c, err)
		return
	}
	if !allowed {
		writeError(c, http.StatusForbidden, "forbidden", "You cannot modify this document.")
		return
	}
	var input struct {
		AttemptID  uuid.UUID `json:"upload_attempt_id"`
		Phase      string    `json:"phase"`
		Category   string    `json:"category"`
		PageNumber *int      `json:"page_number"`
		HTTPStatus *int      `json:"http_status"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.AttemptID == uuid.Nil ||
		!((input.Phase == "preflight_or_network" && input.Category == "fetch_rejected") ||
			(input.Phase == "put" && input.Category == "http_rejected") ||
			(input.Phase == "confirmation" && input.Category == "confirmation_unknown")) ||
		(input.Category == "confirmation_unknown") != (input.PageNumber == nil) ||
		(input.Category == "http_rejected") != (input.HTTPStatus != nil) ||
		(input.HTTPStatus != nil && (*input.HTTPStatus < 300 || *input.HTTPStatus > 599)) {
		writeValidationError(c, map[string]string{"body": "Upload observation is invalid."})
		return
	}
	if document.UploadState != "created" && document.UploadState != "pending" && !(input.Category == "confirmation_unknown" && document.UploadState == "uploaded") {
		writeError(c, http.StatusConflict, "upload_not_reportable", "Upload is no longer reportable.")
		return
	}
	status := h.uploadReports.consume(actor, documentID, input.AttemptID, input.PageNumber, input.Category)
	if status != http.StatusNoContent {
		switch status {
		case http.StatusNotFound:
			writeError(c, status, "upload_attempt_not_found", "Upload attempt is unavailable.")
		case http.StatusTooManyRequests:
			writeError(c, status, "upload_report_limited", "Upload observations are temporarily limited.")
		case http.StatusConflict:
			writeError(c, status, "upload_already_reported", "Upload observation was already received.")
		default:
			writeValidationError(c, map[string]string{"page_number": "Page is not part of the prepared upload."})
		}
		return
	}
	audit := log.Logger.Level(zerolog.TraceLevel)
	event := audit.Warn().Str("event", "client_observed_upload_failure").Str("source", "browser").
		Str("request_id", requestID(c)).Str("document_id", documentID.String()).
		Str("upload_attempt_id", input.AttemptID.String()).Str("phase", input.Phase).Str("category", input.Category)
	if input.PageNumber != nil {
		event = event.Int("page_number", *input.PageNumber)
	}
	if input.HTTPStatus != nil {
		event = event.Int("http_status", *input.HTTPStatus)
	}
	event.Msg("browser reported an upload observation")
	c.Status(http.StatusNoContent)
}
