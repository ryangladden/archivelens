package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresStore struct {
	db *pgxpool.Pool
}

func NewPostgresStore(db *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) RegistrationAvailable(ctx context.Context) (bool, error) {
	var available bool
	err := s.db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users)`).Scan(&available)
	return available, diagnostics.At(err)
}

func (s *PostgresStore) CreateInitialPasswordUser(ctx context.Context, user User, passwordHash []byte) (User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return User{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)

	// Serialize bootstrap attempts so concurrent requests cannot create multiple owners.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(71873918764243)`); err != nil {
		return User{}, diagnostics.At(err)
	}
	var usersExist bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&usersExist); err != nil {
		return User{}, diagnostics.At(err)
	}
	if usersExist {
		return User{}, ErrRegistrationClosed
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO users (id, email, first_name, last_name, role, password_reset_required)
		VALUES ($1, $2, $3, $4, 'admin', false)`, user.ID, user.Email, user.FirstName, user.LastName); err != nil {
		return User{}, diagnostics.At(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_methods (id, user_id, method, password_hash)
		VALUES ($1, $2, 'password', $3)`, uuid.New(), user.ID, passwordHash); err != nil {
		return User{}, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, diagnostics.At(err)
	}
	return user, nil
}

func (s *PostgresStore) PasswordIdentityByEmail(ctx context.Context, email string) (PasswordIdentity, error) {
	var identity PasswordIdentity
	err := s.db.QueryRow(ctx, `
		SELECT u.id, u.email, u.first_name, u.last_name, u.role, u.password_reset_required, a.password_hash
		FROM users u
		JOIN auth_methods a ON a.user_id = u.id AND a.method = 'password'
		WHERE lower(u.email) = lower($1)`, email,
	).Scan(&identity.ID, &identity.Email, &identity.FirstName, &identity.LastName, &identity.Role, &identity.PasswordResetRequired, &identity.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return PasswordIdentity{}, ErrInvalidCredentials
	}
	if err != nil {
		return PasswordIdentity{}, diagnostics.At(err)
	}
	return identity, nil
}

func (s *PostgresStore) CreateSession(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)`, uuid.New(), userID, tokenHash, expiresAt)
	return diagnostics.At(err)
}

func (s *PostgresStore) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return diagnostics.At(err)
}

func (s *PostgresStore) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error) {
	var user User
	err := s.db.QueryRow(ctx, `
		UPDATE sessions s
		SET last_seen_at = $2
		FROM users u
		WHERE s.token_hash = $1 AND s.expires_at > $2 AND u.id = s.user_id
		RETURNING u.id, u.email, u.first_name, u.last_name, u.role, u.password_reset_required`, tokenHash, now,
	).Scan(&user.ID, &user.Email, &user.FirstName, &user.LastName, &user.Role, &user.PasswordResetRequired)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrInvalidCredentials
	}
	return user, diagnostics.At(err)
}

func (s *PostgresStore) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.Query(ctx, `SELECT id, email, first_name, last_name, role, password_reset_required FROM users ORDER BY last_name, first_name, id`)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Email, &user.FirstName, &user.LastName, &user.Role, &user.PasswordResetRequired); err != nil {
			return nil, diagnostics.At(err)
		}
		users = append(users, user)
	}
	return users, diagnostics.At(rows.Err())
}

func (s *PostgresStore) CreateManagedPasswordUser(ctx context.Context, user User, passwordHash []byte) (User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return User{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO users (id,email,first_name,last_name,role,password_reset_required) VALUES ($1,$2,$3,$4,'user',true)`, user.ID, user.Email, user.FirstName, user.LastName)
	if err != nil {
		if isDuplicateEmail(err) {
			return User{}, ErrEmailExists
		}
		return User{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO auth_methods (id,user_id,method,password_hash) VALUES ($1,$2,'password',$3)`, uuid.New(), user.ID, passwordHash); err != nil {
		return User{}, diagnostics.At(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return User{}, diagnostics.At(err)
	}
	return user, nil
}

// Only the known normalized-email index proves an account-name conflict.
// Other unique violations (or an unknown constraint) are infrastructure faults.
func isDuplicateEmail(err error) bool {
	var pgError *pgconn.PgError
	return errors.As(err, &pgError) && pgError.Code == "23505" && pgError.ConstraintName == "users_email_normalized_idx"
}

func (s *PostgresStore) DeleteManagedUser(ctx context.Context, userID uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(71873918764244)`); err != nil {
		return diagnostics.At(err)
	}
	var role string
	if err = tx.QueryRow(ctx, `SELECT role FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(&role); errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	} else if err != nil {
		return diagnostics.At(err)
	}
	if role == "admin" {
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role='admin'`).Scan(&count); err != nil {
			return diagnostics.At(err)
		}
		if count <= 1 {
			return ErrLastAdmin
		}
	}
	var owns bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document_permissions WHERE user_id=$1 AND permission='own') OR EXISTS (SELECT 1 FROM person_permissions WHERE user_id=$1 AND permission='own')`, userID).Scan(&owns); err != nil {
		return diagnostics.At(err)
	}
	if owns {
		return ErrUserOwnsResources
	}
	if _, err = tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID); err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash []byte) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `UPDATE auth_methods SET password_hash=$2 WHERE user_id=$1 AND method='password'`, userID, passwordHash)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	if _, err = tx.Exec(ctx, `UPDATE users SET password_reset_required=false, updated_at=now() WHERE id=$1`, userID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}
