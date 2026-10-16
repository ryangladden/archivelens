package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type memoryAuthStore struct {
	identity    PasswordIdentity
	identityErr error
	tokenHash   []byte
	expiresAt   time.Time
	deleted     bool
	registered  bool
}

func (s *memoryAuthStore) RegistrationAvailable(context.Context) (bool, error) {
	return !s.registered, nil
}

func (s *memoryAuthStore) CreateInitialPasswordUser(_ context.Context, user User, passwordHash []byte) (User, error) {
	if s.registered {
		return User{}, ErrRegistrationClosed
	}
	s.registered = true
	s.identity = PasswordIdentity{User: user, PasswordHash: passwordHash}
	return user, nil
}

func (s *memoryAuthStore) PasswordIdentityByEmail(context.Context, string) (PasswordIdentity, error) {
	return s.identity, s.identityErr
}

func (s *memoryAuthStore) CreateSession(_ context.Context, _ uuid.UUID, tokenHash []byte, expiresAt time.Time) error {
	s.tokenHash = append([]byte(nil), tokenHash...)
	s.expiresAt = expiresAt
	return nil
}

func (s *memoryAuthStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	if string(tokenHash) != string(s.tokenHash) {
		return errors.New("unexpected token hash")
	}
	s.deleted = true
	return nil
}

func (s *memoryAuthStore) UserBySession(_ context.Context, tokenHash []byte, now time.Time) (User, error) {
	if s.deleted || string(tokenHash) != string(s.tokenHash) || !now.Before(s.expiresAt) {
		return User{}, ErrInvalidCredentials
	}
	return s.identity.User, nil
}
func (s *memoryAuthStore) ListUsers(context.Context) ([]User, error) {
	return []User{s.identity.User}, nil
}
func (s *memoryAuthStore) CreateManagedPasswordUser(_ context.Context, user User, hash []byte) (User, error) {
	s.identity = PasswordIdentity{User: user, PasswordHash: hash}
	return user, nil
}
func (s *memoryAuthStore) DeleteManagedUser(context.Context, uuid.UUID) error {
	s.deleted = true
	return nil
}
func (s *memoryAuthStore) UpdatePassword(_ context.Context, _ uuid.UUID, hash []byte) error {
	s.identity.PasswordHash = hash
	s.identity.PasswordResetRequired = false
	s.deleted = false
	return nil
}

func TestSessionLifecycleUsesOpaqueToken(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse battery staple"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	store := &memoryAuthStore{identity: PasswordIdentity{
		User:         User{ID: uuid.New(), Email: "person@example.com", FirstName: "Archive", LastName: "User"},
		PasswordHash: hash,
	}}
	service := NewService(store, time.Hour)
	fixedNow := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixedNow }

	user, token, expiresAt, err := service.Login(context.Background(), " PERSON@example.com ", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != store.identity.ID {
		t.Fatalf("got user %s, want %s", user.ID, store.identity.ID)
	}
	if token == "" {
		t.Fatal("expected an opaque session token")
	}
	if string(store.tokenHash) == token {
		t.Fatal("store received the raw session token")
	}
	if !expiresAt.Equal(fixedNow.Add(time.Hour)) {
		t.Fatalf("unexpected expiry: %s", expiresAt)
	}

	authenticated, err := service.Authenticate(context.Background(), token)
	if err != nil || authenticated.ID != user.ID {
		t.Fatalf("authenticate failed: %v", err)
	}
	if err := service.Logout(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), token); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials after logout, got %v", err)
	}
}

func TestUserManagementRequiresAdministrator(t *testing.T) {
	service := NewService(&memoryAuthStore{}, time.Hour)
	user := User{ID: uuid.New(), Role: "user"}
	if _, err := service.ListUsers(context.Background(), user); !errors.Is(err, ErrForbidden) {
		t.Fatalf("list users error = %v", err)
	}
	if _, err := service.CreateUser(context.Background(), user, "new@example.com", "New", "User", "temporary password"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("create user error = %v", err)
	}
	if err := service.DeleteUser(context.Background(), user, uuid.New()); !errors.Is(err, ErrForbidden) {
		t.Fatalf("delete user error = %v", err)
	}
}

func TestAdministratorCannotDeleteSelf(t *testing.T) {
	service := NewService(&memoryAuthStore{}, time.Hour)
	admin := User{ID: uuid.New(), Role: "admin"}
	if err := service.DeleteUser(context.Background(), admin, admin.ID); !errors.Is(err, ErrDeleteSelf) {
		t.Fatalf("delete self error = %v", err)
	}
}

func TestAdministratorCreatesUserWithTemporaryPassword(t *testing.T) {
	store := &memoryAuthStore{}
	service := NewService(store, time.Hour)
	created, err := service.CreateUser(context.Background(), User{ID: uuid.New(), Role: "admin"}, " NEW@example.com ", " New ", " User ", "temporary password")
	if err != nil {
		t.Fatal(err)
	}
	if created.Email != "new@example.com" || created.Role != "user" || !created.PasswordResetRequired {
		t.Fatalf("unexpected managed user: %#v", created)
	}
	if bcrypt.CompareHashAndPassword(store.identity.PasswordHash, []byte("temporary password")) != nil {
		t.Fatal("temporary password was not stored as a bcrypt hash")
	}
}

func TestChangePasswordClearsResetRequirementAndReplacesSessions(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("temporary password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := User{ID: uuid.New(), Email: "person@example.com", Role: "user", PasswordResetRequired: true}
	store := &memoryAuthStore{identity: PasswordIdentity{User: user, PasswordHash: hash}}
	service := NewService(store, time.Hour)
	token, _, err := service.ChangePassword(context.Background(), user, "temporary password", "a permanent password")
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || store.identity.PasswordResetRequired {
		t.Fatalf("password reset was not completed: %#v", store.identity.User)
	}
	if bcrypt.CompareHashAndPassword(store.identity.PasswordHash, []byte("a permanent password")) != nil {
		t.Fatal("new password was not stored")
	}
}

func TestChangePasswordPreservesIdentityStoreErrors(t *testing.T) {
	storeErr := errors.New("database unavailable")
	service := NewService(&memoryAuthStore{identityErr: storeErr}, time.Hour)

	_, _, err := service.ChangePassword(context.Background(), User{Email: "person@example.com"}, "current password", "new password")
	if !errors.Is(err, storeErr) {
		t.Fatalf("change password error = %v, want underlying store error", err)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("the right password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryAuthStore{identity: PasswordIdentity{PasswordHash: hash}}, time.Hour)
	if _, _, _, err := service.Login(context.Background(), "person@example.com", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials, got %v", err)
	}
}

func TestRegisterInitialCreatesTheOnlyUserAndSession(t *testing.T) {
	store := &memoryAuthStore{}
	service := NewService(store, time.Hour)

	user, token, _, err := service.RegisterInitial(
		context.Background(), " OWNER@example.com ", " Archive ", " Owner ", "correct horse battery staple",
	)
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "owner@example.com" || user.FirstName != "Archive" || user.LastName != "Owner" {
		t.Fatalf("registration was not normalized: %#v", user)
	}
	if token == "" {
		t.Fatal("expected registration to create a session")
	}
	if _, _, _, err := service.RegisterInitial(
		context.Background(), "second@example.com", "Second", "Owner", "correct horse battery staple",
	); !errors.Is(err, ErrRegistrationClosed) {
		t.Fatalf("expected registration to close after first user, got %v", err)
	}
}
