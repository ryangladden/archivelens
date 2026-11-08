package discovery

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSelfPersonRechecksUserAndPersonPermission(t *testing.T) {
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
	for _, sql := range []string{
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY, first_name text, last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid, user_id uuid)`,
		`CREATE TEMP TABLE user_self_persons (user_id uuid PRIMARY KEY, person_id uuid)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, person := uuid.New(), uuid.New(), uuid.New()
	for _, sql := range []struct {
		text string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Ryan','Gladden')`, []any{person}},
		{`INSERT INTO person_permissions VALUES ($1,$2)`, []any{person, user}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, person}},
	} {
		if _, err := db.Exec(ctx, sql.text, sql.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresPersons{DB: db}
	got, err := store.SelfPerson(ctx, user)
	if err != nil || got == nil || got.PersonID == nil || *got.PersonID != person || got.Name != "Ryan Gladden" {
		t.Fatalf("own self missing: %v", err)
	}
	got, err = store.SelfPerson(ctx, other)
	if err != nil || got != nil {
		t.Fatalf("other user saw private selection: %v", err)
	}
	worker := sample()
	worker.Interpretation = Interpretation{SelfAuthorshipPhrase: str("I wrote"), DocumentTypes: []string{"letter"}}
	service := Service{Parser: &parserStub{result: worker}, Persons: store}
	plan, err := service.PlanAutomaticCriteria(ctx, user, "letters I wrote", &automaticPeopleStub{})
	if err != nil || plan.SelfAuthorProposal == nil || plan.SelfAuthorProposal.ID != person ||
		!containsCode(plan.Unserved, "self_authorship_requires_confirmation") || len(plan.People) != 0 {
		t.Fatal("explicit user-owned self designation missing from diagnostic plan", plan, err)
	}
	plan, err = service.PlanAutomaticCriteria(ctx, other, "letters I wrote", &automaticPeopleStub{})
	if err != nil || plan.SelfAuthorProposal != nil || !containsCode(plan.Unserved, "self_authorship_requires_identity") {
		t.Fatal("another user saw a private self designation", plan, err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	got, err = store.SelfPerson(ctx, user)
	if err != nil || got != nil {
		t.Fatalf("revoked Person leaked: %v", err)
	}
	plan, err = service.PlanAutomaticCriteria(ctx, user, "letters I wrote", &automaticPeopleStub{})
	if err != nil || plan.SelfAuthorProposal != nil || !containsCode(plan.Unserved, "self_authorship_requires_identity") {
		t.Fatal("revoked self designation leaked from diagnostic plan", plan, err)
	}
}
