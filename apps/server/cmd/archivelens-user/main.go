package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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
		fail(err)
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fail(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		fail(err)
	}
	defer tx.Rollback(ctx)
	userID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO users (id, email, first_name, last_name, role) VALUES ($1,$2,$3,$4,'admin')`,
		userID, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSpace(*firstName), strings.TrimSpace(*lastName))
	if err != nil {
		fail(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO auth_methods (id, user_id, method, password_hash) VALUES ($1,$2,'password',$3)`,
		uuid.New(), userID, hash)
	if err != nil {
		fail(err)
	}
	if err := tx.Commit(ctx); err != nil {
		fail(err)
	}
	fmt.Printf("created user %s\n", userID)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
