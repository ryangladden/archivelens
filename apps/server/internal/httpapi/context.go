package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
)

const (
	sessionCookie = "archive_lens_session"
	userKey       = "authenticated_user"
	requestIDKey  = "request_id"
)

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if _, err := uuid.Parse(requestID); err != nil {
			requestID = uuid.NewString()
		}
		c.Set(requestIDKey, requestID)
		c.Header("X-Request-ID", requestID)
		c.Next()
	}
}

func requestID(c *gin.Context) string {
	value, ok := c.Get(requestIDKey)
	if !ok {
		return ""
	}
	return value.(string)
}

func Authentication(service *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(sessionCookie)
		if err != nil {
			writeError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required.")
			c.Abort()
			return
		}
		user, err := service.Authenticate(c.Request.Context(), token)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCredentials) {
				writeError(c, http.StatusUnauthorized, "unauthorized", "The session is invalid or expired.")
			} else {
				writeError(c, http.StatusInternalServerError, "internal_error", "The session could not be verified.")
			}
			c.Abort()
			return
		}
		c.Set(userKey, user)
		c.Next()
	}
}

func authenticatedUser(c *gin.Context) auth.User {
	return c.MustGet(userKey).(auth.User)
}

func RequirePasswordResetCompleted() gin.HandlerFunc {
	return func(c *gin.Context) {
		if authenticatedUser(c).PasswordResetRequired {
			writeError(c, http.StatusForbidden, "password_reset_required", "Change your temporary password before continuing.")
			c.Abort()
			return
		}
		c.Next()
	}
}

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if authenticatedUser(c).Role != "admin" {
			writeError(c, http.StatusForbidden, "forbidden", "Administrator access is required.")
			c.Abort()
			return
		}
		c.Next()
	}
}

func InternalAuthentication(expectedToken string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer "+expectedToken {
			writeError(c, http.StatusUnauthorized, "unauthorized", "Valid service credentials are required.")
			c.Abort()
			return
		}
		c.Next()
	}
}
