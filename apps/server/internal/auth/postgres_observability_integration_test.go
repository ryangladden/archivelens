package auth

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestAccountLookupFailuresOnDisposableDatabase(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_OBSERVABILITY_DISPOSABLE_DB_URL")
	if url == "" {
		t.Skip("isolated observability PostgreSQL URL unavailable")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil || cfg.ConnConfig.Database != "observability_probe" || cfg.ConnConfig.Host != "127.0.0.1" {
		t.Fatal("refusing non-disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("isolated pool unavailable")
	}
	defer db.Close()
	var name string
	if db.QueryRow(ctx, "SELECT current_database()").Scan(&name) != nil || name != "observability_probe" {
		t.Fatal("refusing non-disposable database")
	}
	// A private schema avoids collisions with other isolated tests and never touches an application schema.
	_, err = db.Exec(ctx, `CREATE SCHEMA auth_observability; CREATE TABLE auth_observability.users(id text,email text,first_name text,last_name text,role text,password_reset_required boolean); CREATE TABLE auth_observability.auth_methods(user_id text,method text,password_hash bytea)`)
	if err != nil {
		t.Fatal("isolated fixture unavailable")
	}
	defer db.Exec(context.Background(), `DROP SCHEMA auth_observability CASCADE`)
	cfg.ConnConfig.RuntimeParams = map[string]string{"search_path": "auth_observability"}
	scoped, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("isolated pool unavailable")
	}
	defer scoped.Close()
	store := NewPostgresStore(scoped)
	_, err = store.PasswordIdentityByEmail(ctx, "private@example.invalid")
	if !errors.Is(err, ErrInvalidCredentials) || diagnostics.Location(err) != "" {
		t.Fatal("expected no-row identity lookup changed")
	}
	_, err = scoped.Exec(ctx, `INSERT INTO auth_observability.users VALUES ('not-a-uuid','private@example.invalid','Private','User','user',false); INSERT INTO auth_observability.auth_methods VALUES ('not-a-uuid','password',decode('00','hex'))`)
	if err != nil {
		t.Fatal("isolated fixture unavailable")
	}
	_, err = store.PasswordIdentityByEmail(ctx, "private@example.invalid")
	if err == nil || errors.Is(err, ErrInvalidCredentials) || !strings.Contains(diagnostics.Location(err), "auth/postgres.go:") {
		t.Fatal("scan failure disguised as invalid credentials")
	}
	_, err = scoped.Exec(ctx, `DROP TABLE auth_observability.auth_methods`)
	if err != nil {
		t.Fatal("isolated fixture unavailable")
	}
	_, err = store.PasswordIdentityByEmail(ctx, "private@example.invalid")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42P01" || !strings.Contains(diagnostics.Location(err), "auth/postgres.go:") {
		t.Fatal("SQLSTATE or adapter origin lost")
	}
	scoped.Close()
	_, err = store.PasswordIdentityByEmail(ctx, "private@example.invalid")
	if err == nil || errors.Is(err, ErrInvalidCredentials) || diagnostics.Location(err) == "" {
		t.Fatal("connection failure disguised as bad password")
	}
}
