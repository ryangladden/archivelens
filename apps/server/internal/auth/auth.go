package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	"golang.org/x/crypto/bcrypt"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

var (
	ErrInvalidRegistration = errors.New("invalid registration")
	ErrRegistrationClosed  = errors.New("registration is closed")
	ErrForbidden           = errors.New("forbidden")
	ErrUserNotFound        = errors.New("user not found")
	ErrEmailExists         = errors.New("email already exists")
	ErrDeleteSelf          = errors.New("cannot delete own account")
	ErrLastAdmin           = errors.New("cannot delete last admin")
	ErrUserOwnsResources   = errors.New("user owns archive resources")
	ErrInvalidPassword     = errors.New("invalid password")
)

// A fixed valid bcrypt hash keeps unknown-user and wrong-password work comparable.
var dummyPasswordHash = []byte("$2a$10$7EqJtq98hPqEX7fNZaFWoO5nPiQxgLqR7bVT3z9T8wVv1M8jM9bna")

type User struct {
	ID                    uuid.UUID `json:"id"`
	Email                 string    `json:"email"`
	FirstName             string    `json:"first_name"`
	LastName              string    `json:"last_name"`
	Role                  string    `json:"role"`
	PasswordResetRequired bool      `json:"password_reset_required"`
}

type PasswordIdentity struct {
	User
	PasswordHash []byte
}

type Store interface {
	RegistrationAvailable(context.Context) (bool, error)
	CreateInitialPasswordUser(context.Context, User, []byte) (User, error)
	PasswordIdentityByEmail(context.Context, string) (PasswordIdentity, error)
	CreateSession(context.Context, uuid.UUID, []byte, time.Time) error
	DeleteSession(context.Context, []byte) error
	UserBySession(context.Context, []byte, time.Time) (User, error)
	ListUsers(context.Context) ([]User, error)
	CreateManagedPasswordUser(context.Context, User, []byte) (User, error)
	DeleteManagedUser(context.Context, uuid.UUID) error
	UpdatePassword(context.Context, uuid.UUID, []byte) error
}

type Service struct {
	store           Store
	sessionLifetime time.Duration
	now             func() time.Time
}

func NewService(store Store, sessionLifetime time.Duration) *Service {
	return &Service{store: store, sessionLifetime: sessionLifetime, now: time.Now}
}

func (s *Service) RegistrationAvailable(ctx context.Context) (bool, error) {
	available, err := s.store.RegistrationAvailable(ctx)
	return available, diagnostics.At(err)
}

func (s *Service) RegisterInitial(ctx context.Context, email, firstName, lastName, password string) (User, string, time.Time, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	firstName = strings.TrimSpace(firstName)
	lastName = strings.TrimSpace(lastName)
	if email == "" || firstName == "" || lastName == "" || len(password) < 12 || len(password) > 72 {
		return User{}, "", time.Time{}, ErrInvalidRegistration
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, "", time.Time{}, diagnostics.At(fmt.Errorf("hash password: %w", err))
	}
	user, err := s.store.CreateInitialPasswordUser(ctx, User{
		ID: uuid.New(), Email: email, FirstName: firstName, LastName: lastName, Role: "admin",
	}, passwordHash)
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	return s.createSession(ctx, user)
}

func (s *Service) ListUsers(ctx context.Context, actor User) ([]User, error) {
	if actor.Role != "admin" {
		return nil, ErrForbidden
	}
	return s.store.ListUsers(ctx)
}

func (s *Service) CreateUser(ctx context.Context, actor User, email, firstName, lastName, temporaryPassword string) (User, error) {
	if actor.Role != "admin" {
		return User{}, ErrForbidden
	}
	email = strings.TrimSpace(strings.ToLower(email))
	firstName = strings.TrimSpace(firstName)
	lastName = strings.TrimSpace(lastName)
	if email == "" || firstName == "" || lastName == "" || len(temporaryPassword) < 12 || len(temporaryPassword) > 72 {
		return User{}, ErrInvalidRegistration
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(temporaryPassword), bcrypt.DefaultCost)
	if err != nil {
		return User{}, diagnostics.At(fmt.Errorf("hash temporary password: %w", err))
	}
	return s.store.CreateManagedPasswordUser(ctx, User{ID: uuid.New(), Email: email, FirstName: firstName, LastName: lastName, Role: "user", PasswordResetRequired: true}, hash)
}

func (s *Service) DeleteUser(ctx context.Context, actor User, userID uuid.UUID) error {
	if actor.Role != "admin" {
		return ErrForbidden
	}
	if actor.ID == userID {
		return ErrDeleteSelf
	}
	return s.store.DeleteManagedUser(ctx, userID)
}

func (s *Service) ChangePassword(ctx context.Context, user User, currentPassword, newPassword string) (string, time.Time, error) {
	if len(newPassword) < 12 || len(newPassword) > 72 || currentPassword == "" || newPassword == currentPassword {
		return "", time.Time{}, ErrInvalidPassword
	}
	identity, err := s.store.PasswordIdentityByEmail(ctx, user.Email)
	if errors.Is(err, ErrInvalidCredentials) {
		return "", time.Time{}, ErrInvalidPassword
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("load password identity: %w", err)
	}
	if bcrypt.CompareHashAndPassword(identity.PasswordHash, []byte(currentPassword)) != nil {
		return "", time.Time{}, ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", time.Time{}, diagnostics.At(err)
	}
	if err := s.store.UpdatePassword(ctx, user.ID, hash); err != nil {
		return "", time.Time{}, err
	}
	_, token, expiresAt, err := s.createSession(ctx, User{ID: user.ID, Email: user.Email, FirstName: user.FirstName, LastName: user.LastName, Role: user.Role})
	return token, expiresAt, err
}

func (s *Service) Login(ctx context.Context, email, password string) (User, string, time.Time, error) {
	identity, err := s.store.PasswordIdentityByEmail(ctx, strings.TrimSpace(strings.ToLower(email)))
	if err != nil && !errors.Is(err, ErrInvalidCredentials) {
		return User{}, "", time.Time{}, diagnostics.At(fmt.Errorf("load password identity: %w", err))
	}
	hash := identity.PasswordHash
	if errors.Is(err, ErrInvalidCredentials) {
		hash = dummyPasswordHash
	}
	passwordErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	if err != nil || passwordErr != nil {
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}

	return s.createSession(ctx, identity.User)
}

func (s *Service) createSession(ctx context.Context, user User) (User, string, time.Time, error) {
	token, tokenHash, err := newSessionToken()
	if err != nil {
		return User{}, "", time.Time{}, fmt.Errorf("generate session token: %w", err)
	}
	expiresAt := s.now().Add(s.sessionLifetime)
	if err := s.store.CreateSession(ctx, user.ID, tokenHash, expiresAt); err != nil {
		return User{}, "", time.Time{}, diagnostics.At(fmt.Errorf("create session: %w", err))
	}
	return user, token, expiresAt, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrInvalidCredentials
	}
	user, err := s.store.UserBySession(ctx, hashToken(token), s.now())
	if err != nil {
		return User{}, diagnostics.At(err)
	}
	return user, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return diagnostics.At(s.store.DeleteSession(ctx, hashToken(token)))
}

func newSessionToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, diagnostics.At(err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

func hashToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}
