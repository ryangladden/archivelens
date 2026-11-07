package discovery

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresAssemblyDraftScopesUserAndRechecksPrivateAliasOnOpen(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY, first_name text, last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid, user_id uuid)`,
		`CREATE TEMP TABLE person_aliases (person_id uuid, user_id uuid, alias text)`,
		`CREATE TEMP TABLE discovery_review_drafts (id uuid PRIMARY KEY, user_id uuid NOT NULL, assembly_version text NOT NULL, payload jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now())`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	user, other, id := uuid.New(), uuid.New(), uuid.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Ada','Smith')`, []any{id}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{id, user}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'private Ada')`, []any{id, user}},
	} {
		if _, err := db.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	service := Service{Parser: &parserStub{}, Persons: PostgresPersons{DB: db}, Drafts: PostgresAssemblyDrafts{DB: db},
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	input := assembledFixture(id)
	input.Author.Name = "private Ada"
	saved, err := service.SaveAssembly(ctx, user, input)
	if err != nil || saved.ID == uuid.Nil {
		t.Fatal("could not save alias-scoped review", err)
	}
	second, err := service.SaveAssembly(ctx, user, input)
	if err != nil || second.ID == saved.ID {
		t.Fatal("second private draft could not be saved", err)
	}
	if err := (PostgresAssemblyDrafts{DB: db}).Create(ctx, other, uuid.New(), []byte(`{"query":"other user's private text"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_review_drafts SET created_at='2026-11-06 12:00:00+00' WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	firstPage, err := service.ListAssemblies(ctx, user, "", 1)
	if err != nil || len(firstPage.Drafts) != 1 || firstPage.NextCursor == "" {
		t.Fatal("owner's bounded draft list failed", err)
	}
	secondPage, err := service.ListAssemblies(ctx, user, firstPage.NextCursor, 1)
	if err != nil || len(secondPage.Drafts) != 1 || secondPage.NextCursor != "" || secondPage.Drafts[0].ID == firstPage.Drafts[0].ID {
		t.Fatal("draft cursor skipped a same-time row or leaked another user's draft", err)
	}
	if firstPage.Drafts[0].ID != saved.ID && secondPage.Drafts[0].ID != saved.ID ||
		firstPage.Drafts[0].ID != second.ID && secondPage.Drafts[0].ID != second.ID {
		t.Fatal("owner's drafts missing from user-scoped listing")
	}
	if _, err := service.OpenAssembly(ctx, other, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("other user opened saved review")
	}
	if err := service.DeleteAssembly(ctx, other, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("other user deleted saved review")
	}
	if _, err := service.OpenAssembly(ctx, user, saved.ID); err != nil {
		t.Fatal("owner could not open review", err)
	}
	bea := uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Bea','')`, []any{bea}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{bea, user}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'private Bea')`, []any{bea, user}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	plural := input
	plural.AuthorAlternatives = []ReviewedPerson{{Name: "private Bea", PersonID: bea.String()}}
	pluralSaved, err := service.SaveAssembly(ctx, user, plural)
	if err != nil {
		t.Fatal("second private author could not be saved", err)
	}
	if opened, err := service.OpenAssembly(ctx, user, pluralSaved.ID); err != nil || len(opened.Input.AuthorAlternatives) != 1 {
		t.Fatal("extra reviewed author lost on draft open", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE person_id=$1 AND user_id=$2`, bea, user); err != nil {
		t.Fatal(err)
	}
	if opened, err := service.OpenAssembly(ctx, user, pluralSaved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) || len(opened.Input.AuthorAlternatives) != 0 {
		t.Fatal("revoked additional author leaked from saved review", err)
	}
	if err := service.DeleteAssembly(ctx, user, pluralSaved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE person_id=$1 AND user_id=$2`, id, user); err != nil {
		t.Fatal(err)
	}
	if value, err := service.OpenAssembly(ctx, user, saved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) || value.Input.Author != nil {
		t.Fatal("revoked alias leaked from saved review")
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'private Ada')`, id, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_review_drafts SET assembly_version='future-incompatible-version' WHERE id=$1`, saved.ID); err != nil {
		t.Fatal(err)
	}
	if value, err := service.OpenAssembly(ctx, user, saved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) || value.Input.Author != nil {
		t.Fatal("incompatible saved review version exposed private input")
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_review_drafts SET assembly_version=$2 WHERE id=$1`, saved.ID, AssemblyVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, id, user); err != nil {
		t.Fatal(err)
	}
	if value, err := service.OpenAssembly(ctx, user, saved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) || value.Input.Author != nil {
		t.Fatal("revoked Person permission leaked")
	}
	if err := service.DeleteAssembly(ctx, user, saved.ID); err != nil {
		t.Fatal("owner could not delete revoked draft", err)
	}
	if _, err := service.OpenAssembly(ctx, user, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("deleted review still exists")
	}
}
