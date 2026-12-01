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
)

// Portrait tickets attest only to authorized preparation, not to either PUT.
// No signed URL, filename or image bytes are retained.
type portraitTicket struct {
	user, person uuid.UUID
	expires      time.Time
	variants     map[string]bool
	confirmation bool
	reports      int
}
type portraitReports struct {
	mu      sync.Mutex
	tickets map[uuid.UUID]*portraitTicket
	window  time.Time
	count   int
}

func (r *portraitReports) prepare(user, person uuid.UUID, expiry time.Time) uuid.UUID {
	now := time.Now()
	limit := now.Add(15 * time.Minute)
	if !expiry.IsZero() && expiry.Before(limit) {
		limit = expiry
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tickets == nil {
		r.tickets = make(map[uuid.UUID]*portraitTicket)
	}
	for id, ticket := range r.tickets {
		if !ticket.expires.After(now) {
			delete(r.tickets, id)
		}
	}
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
	r.tickets[id] = &portraitTicket{user: user, person: person, expires: limit, variants: map[string]bool{"portrait": false, "thumbnail": false}}
	return id
}
func (r *portraitReports) consume(user, person, id uuid.UUID, variant, category string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	ticket := r.tickets[id]
	if ticket == nil || ticket.user != user || ticket.person != person || !ticket.expires.After(now) {
		return http.StatusNotFound
	}
	if r.window.IsZero() || now.Sub(r.window) >= time.Minute {
		r.window, r.count = now, 0
	}
	if category == "confirmation_unknown" {
		if ticket.confirmation {
			return http.StatusConflict
		}
	} else {
		if _, ok := ticket.variants[variant]; !ok {
			return http.StatusBadRequest
		}
		if ticket.variants[variant] {
			return http.StatusConflict
		}
	}
	if r.count >= 120 || ticket.reports >= 3 {
		return http.StatusTooManyRequests
	}
	if category == "confirmation_unknown" {
		ticket.confirmation = true
	} else {
		ticket.variants[variant] = true
	}
	ticket.reports++
	r.count++
	return http.StatusNoContent
}

// ReportPortraitFailure records only the browser's observation. Visibility and
// current edit permission precede body, ticket and portrait-state inspection.
func (h *PersonHandler) ReportPortraitFailure(c *gin.Context) {
	personID, ok := pathUUID(c, "person_id")
	if !ok {
		return
	}
	user := authenticatedUser(c).ID
	person, err := h.service.Get(c.Request.Context(), user, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	allowed, err := h.service.CanReportPortrait(c.Request.Context(), user, personID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	if !allowed {
		writeError(c, http.StatusForbidden, "forbidden", "You cannot modify this Person.")
		return
	}
	var input struct {
		AttemptID  uuid.UUID `json:"upload_attempt_id"`
		Phase      string    `json:"phase"`
		Category   string    `json:"category"`
		Variant    string    `json:"variant"`
		HTTPStatus *int      `json:"http_status"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.AttemptID == uuid.Nil ||
		!((input.Phase == "preflight_or_network" && input.Category == "fetch_rejected") || (input.Phase == "put" && input.Category == "http_rejected") || (input.Phase == "confirmation" && input.Category == "confirmation_unknown")) ||
		(input.Category == "confirmation_unknown" && input.Variant != "") || (input.Category != "confirmation_unknown" && input.Variant != "portrait" && input.Variant != "thumbnail") ||
		(input.Category == "http_rejected") != (input.HTTPStatus != nil) || (input.HTTPStatus != nil && (*input.HTTPStatus < 300 || *input.HTTPStatus > 599)) {
		writeValidationError(c, map[string]string{"body": "Portrait observation is invalid."})
		return
	}
	if person.PortraitState != "created" && person.PortraitState != "pending" && !(input.Category == "confirmation_unknown" && person.PortraitState == "available") {
		writeError(c, http.StatusConflict, "upload_not_reportable", "Portrait upload is no longer reportable.")
		return
	}
	status := h.portraitReports.consume(user, personID, input.AttemptID, input.Variant, input.Category)
	if status != http.StatusNoContent {
		switch status {
		case http.StatusNotFound:
			writeError(c, status, "upload_attempt_not_found", "Upload attempt is unavailable.")
		case http.StatusConflict:
			writeError(c, status, "upload_already_reported", "Upload observation was already received.")
		case http.StatusTooManyRequests:
			writeError(c, status, "upload_report_limited", "Upload observations are temporarily limited.")
		default:
			writeValidationError(c, map[string]string{"variant": "Portrait variant is invalid."})
		}
		return
	}
	// This audit event survives ERROR diagnostic level, just like document reports.
	audit := log.Logger.Level(zerolog.TraceLevel)
	event := audit.Warn().Str("event", "client_observed_portrait_upload_failure").Str("source", "browser").
		Str("request_id", requestID(c)).Str("person_id", personID.String()).Str("upload_attempt_id", input.AttemptID.String()).Str("phase", input.Phase).Str("category", input.Category)
	if input.Variant != "" {
		event = event.Str("variant", input.Variant)
	}
	if input.HTTPStatus != nil {
		event = event.Int("http_status", *input.HTTPStatus)
	}
	event.Msg("browser reported a portrait upload observation")
	c.Status(http.StatusNoContent)
}
