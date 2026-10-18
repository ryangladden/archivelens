package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	email := flag.String("email", "", "login email")
	firstName := flag.String("first-name", "", "first name")
	lastName := flag.String("last-name", "", "last name")
	password := flag.String("password", "", "initial password")
	flag.Parse()
	if *email == "" || *firstName == "" || *lastName == "" || len(*password) < 12 {
		fmt.Fprintln(os.Stderr, "email, first-name, last-name, and a password of at least 12 characters are required")
		os.Exit(2)
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(2)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(*password), bcrypt.DefaultCost)
	if err != nil {
		fail("hash password", diagnostics.At(err))
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fail("connect to database", diagnostics.At(err))
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		fail("begin user creation", diagnostics.At(err))
	}
	defer tx.Rollback(ctx)
	userID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO users (id, email, first_name, last_name, role) VALUES ($1,$2,$3,$4,'admin')`,
		userID, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSpace(*firstName), strings.TrimSpace(*lastName))
	if err != nil {
		fail("create user", diagnostics.At(err))
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO auth_methods (id, user_id, method, password_hash) VALUES ($1,$2,'password',$3)`,
		uuid.New(), userID, hash)
	if err != nil {
		fail("create password authentication", diagnostics.At(err))
	}
	if err := tx.Commit(ctx); err != nil {
		fail("commit user creation", diagnostics.At(err))
	}
	fmt.Printf("created user %s\n", userID)
}

func fail(operation string, err error) {
	fmt.Fprintln(os.Stderr, failureMessage(operation, err))
	os.Exit(1)
}

func failureMessage(operation string, err error) string {
	return fmt.Sprintf("user creation failed during %s (cause_type=%s, cause_origin=%s)", operation, diagnostics.CauseType(err), diagnostics.Location(err))
}
