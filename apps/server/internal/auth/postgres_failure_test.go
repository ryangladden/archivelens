package auth

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestOnlyKnownEmailConstraintIsAnAccountConflict(t *testing.T) {
	for _, tc := range []struct {
		code, constraint string
		email            bool
	}{
		{"23505", "users_email_normalized_idx", true},
		{"23505", "other_private_unique_constraint", false},
		{"23505", "", false},
		{"08006", "users_email_normalized_idx", false},
	} {
		cause := &pgconn.PgError{Code: tc.code, ConstraintName: tc.constraint, Message: "private SQL email password"}
		wrapped := diagnostics.At(cause)
		var pgFailure *pgconn.PgError
		if isDuplicateEmail(wrapped) != tc.email || !errors.Is(wrapped, cause) || !errors.As(wrapped, &pgFailure) || pgFailure.Code != tc.code || wrapped == nil {
			t.Fatalf("database cause/constraint classification lost for %q %q", tc.code, tc.constraint)
		}
	}
	if isDuplicateEmail(errors.New("secret database error")) {
		t.Fatal("non-PostgreSQL error treated as duplicate email")
	}
}
