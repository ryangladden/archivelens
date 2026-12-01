package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

const outcomeCodeKey = "request_outcome_code"

// Codes are assigned at response boundaries, never read from a response body.
func setOutcomeCode(c *gin.Context, code string) {
	if len(code) == 0 || len(code) > 64 {
		return
	}
	for _, ch := range code {
		if ch != '_' && (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return
		}
	}
	c.Set(outcomeCodeKey, code)
}

func outcomeCode(c *gin.Context, status int) string {
	if code, ok := c.Get(outcomeCodeKey); ok {
		if value, valid := code.(string); valid {
			return value
		}
	}
	switch status {
	case 400:
		return "bad_request"
	case 401:
		return "unauthorized"
	case 403:
		return "forbidden"
	case 404:
		return "not_found"
	case 405:
		return "method_not_allowed"
	case 422:
		return "unprocessable_entity"
	case 429:
		return "rate_limited"
	case 500:
		return "internal_error"
	case 503:
		return "service_unavailable"
	default:
		if status >= 500 {
			return "server_error"
		}
		if status >= 400 {
			return "client_error"
		}
		return "ok"
	}
}

func routeTemplate(c *gin.Context) string {
	route := c.FullPath()
	if route == "" || len(route) > 180 || !strings.HasPrefix(route, "/") {
		return "unmatched"
	}
	// FullPath is registered by the server, but do not let a wildcard or dynamic
	// handler accidentally turn a request URL into a log value.
	for _, ch := range route {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '/' && ch != ':' && ch != '-' && ch != '_' && ch != '*' {
			return "unmatched"
		}
	}
	return route
}

func safeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

// RequestOutcome runs once outside recovery and all authentication handlers.
// Error outcomes bypass the diagnostic level, but share its JSON writer.
func RequestOutcome() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		status := c.Writer.Status()
		route := routeTemplate(c)
		if route == "unmatched" && status < 400 {
			return
		} // static web is not an API request
		if status < 400 && (route == "/health/live" || route == "/health/ready") {
			return
		}
		var event *zerolog.Event
		if status >= 400 {
			// Audit outcomes bypass diagnostic filtering, but retain a standard
			// severity for log collectors. 4xx is a request outcome, not a
			// server-side operational ERROR.
			auditLogger := log.Logger.Level(zerolog.TraceLevel)
			if status >= 500 {
				event = auditLogger.Error()
			} else {
				event = auditLogger.Warn()
			}
		} else {
			event = log.Info()
		}
		event.Str("event", "request_outcome").Str("request_id", requestID(c)).
			Str("method", safeMethod(c.Request.Method)).Str("route", route).
			Int("status", status).Str("code", outcomeCode(c, status)).
			Int64("duration_ms", time.Since(start).Milliseconds()).Msg("request completed")
	}
}
