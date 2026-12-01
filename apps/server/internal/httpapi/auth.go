package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
)

type AuthHandler struct {
	service      *auth.Service
	cookieSecure bool
}

func NewAuthHandler(service *auth.Service, cookieSecure bool) *AuthHandler {
	return &AuthHandler{service: service, cookieSecure: cookieSecure}
}

func (h *AuthHandler) Setup(c *gin.Context) {
	available, err := h.service.RegistrationAvailable(c.Request.Context())
	if err != nil {
		writeInternalError(c, err, "Registration status could not be loaded.", errorLogIDs{Operation: "registration_status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"registration_available": available})
}

func (h *AuthHandler) Register(c *gin.Context) {
	var input struct {
		Email     string `json:"email" binding:"required,email"`
		FirstName string `json:"first_name" binding:"required"`
		LastName  string `json:"last_name" binding:"required"`
		Password  string `json:"password" binding:"required,min=12"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "A name, valid email, and password of at least 12 characters are required."})
		return
	}
	user, token, expiresAt, err := h.service.RegisterInitial(
		c.Request.Context(), input.Email, input.FirstName, input.LastName, input.Password,
	)
	switch {
	case errors.Is(err, auth.ErrRegistrationClosed):
		writeError(c, http.StatusConflict, "registration_closed", "The first account has already been created.")
		return
	case errors.Is(err, auth.ErrInvalidRegistration):
		writeValidationError(c, map[string]string{"body": "The registration details are invalid."})
		return
	case err != nil:
		writeInternalError(c, err, "The account could not be created.", errorLogIDs{Operation: "register_account"})
		return
	}
	h.setCookie(c, token, expiresAt)
	c.JSON(http.StatusCreated, user)
}

func (h *AuthHandler) Login(c *gin.Context) {
	var input struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "A valid email and password are required."})
		return
	}
	user, token, expiresAt, err := h.service.Login(c.Request.Context(), input.Email, input.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(c, http.StatusUnauthorized, "invalid_credentials", "The email or password is incorrect.")
		return
	}
	if err != nil {
		writeInternalError(c, err, "The session could not be created.", errorLogIDs{Operation: "login_session"})
		return
	}
	h.setCookie(c, token, expiresAt)
	c.JSON(http.StatusOK, user)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	token, _ := c.Cookie(sessionCookie)
	if err := h.service.Logout(c.Request.Context(), token); err != nil {
		writeInternalError(c, err, "The session could not be removed.", errorLogIDs{Operation: "logout_session"})
		return
	}
	h.setCookie(c, "", time.Unix(0, 0))
	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) Me(c *gin.Context) {
	c.JSON(http.StatusOK, authenticatedUser(c))
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var input struct {
		CurrentPassword string `json:"current_password" binding:"required"`
		NewPassword     string `json:"new_password" binding:"required,min=12,max=72"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "The current password and a new password of 12–72 characters are required."})
		return
	}
	token, expiresAt, err := h.service.ChangePassword(c.Request.Context(), authenticatedUser(c), input.CurrentPassword, input.NewPassword)
	if errors.Is(err, auth.ErrInvalidPassword) {
		writeError(c, http.StatusUnprocessableEntity, "invalid_password", "The current password is incorrect or the new password is invalid.")
		return
	}
	if err != nil {
		writeInternalError(c, err, "The password could not be changed.", errorLogIDs{Operation: "change_password"})
		return
	}
	h.setCookie(c, token, expiresAt)
	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) ListUsers(c *gin.Context) {
	users, err := h.service.ListUsers(c.Request.Context(), authenticatedUser(c))
	if err != nil {
		h.writeAdminError(c, err, "list_users")
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": users})
}

func (h *AuthHandler) CreateUser(c *gin.Context) {
	var input struct {
		Email             string `json:"email" binding:"required,email"`
		FirstName         string `json:"first_name" binding:"required"`
		LastName          string `json:"last_name" binding:"required"`
		TemporaryPassword string `json:"temporary_password" binding:"required,min=12,max=72"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeValidationError(c, map[string]string{"body": "A name, valid email, and temporary password of 12–72 characters are required."})
		return
	}
	user, err := h.service.CreateUser(c.Request.Context(), authenticatedUser(c), input.Email, input.FirstName, input.LastName, input.TemporaryPassword)
	if err != nil {
		h.writeAdminError(c, err, "create_user")
		return
	}
	c.JSON(http.StatusCreated, user)
}

func (h *AuthHandler) DeleteUser(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("user_id"))
	if err != nil {
		writeValidationError(c, map[string]string{"user_id": "User ID must be a UUID."})
		return
	}
	if err := h.service.DeleteUser(c.Request.Context(), authenticatedUser(c), userID); err != nil {
		h.writeAdminError(c, err, "delete_user")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) writeAdminError(c *gin.Context, err error, operation string) {
	switch {
	case errors.Is(err, auth.ErrForbidden):
		writeError(c, http.StatusForbidden, "forbidden", "Administrator access is required.")
	case errors.Is(err, auth.ErrEmailExists):
		writeError(c, http.StatusConflict, "email_exists", "An account already uses that email address.")
	case errors.Is(err, auth.ErrDeleteSelf):
		writeError(c, http.StatusConflict, "delete_self", "You cannot delete your own account.")
	case errors.Is(err, auth.ErrLastAdmin):
		writeError(c, http.StatusConflict, "last_admin", "The final administrator cannot be deleted.")
	case errors.Is(err, auth.ErrUserOwnsResources):
		writeError(c, http.StatusConflict, "user_owns_resources", "Transfer or remove this user's owned Documents and Persons before deleting the account.")
	case errors.Is(err, auth.ErrUserNotFound):
		writeError(c, http.StatusNotFound, "not_found", "User not found.")
	case errors.Is(err, auth.ErrInvalidRegistration):
		writeValidationError(c, map[string]string{"body": "The account details are invalid."})
	default:
		writeInternalError(c, err, "The account operation could not be completed.", errorLogIDs{Operation: operation})
	}
}

func (h *AuthHandler) setCookie(c *gin.Context, token string, expiresAt time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: expiresAt,
		MaxAge: int(time.Until(expiresAt).Seconds()), HttpOnly: true,
		Secure: h.cookieSecure, SameSite: http.SameSiteStrictMode,
	})
}
