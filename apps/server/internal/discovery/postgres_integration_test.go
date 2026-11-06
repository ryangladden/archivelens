package discovery

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCandidatesRequirePersonPermissionAndPrivateAlias(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1 // temp tables must stay on the same connection
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, statement := range []string{
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY, first_name text, last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid, user_id uuid)`,
		`CREATE TEMP TABLE person_aliases (person_id uuid, user_id uuid, alias text)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	visible, hidden, another, thirdAda := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		id          uuid.UUID
		first, last string
	}{
		{visible, "Ada", "Smith"}, {hidden, "Hidden", "Smith"}, {another, "Ada", "Jones"},
		{thirdAda, "Ada", "Miller"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO persons VALUES ($1,$2,$3)`, row.id, row.first, row.last); err != nil {
			t.Fatal(err)
		}
	}
	for _, person := range []uuid.UUID{visible, another, thirdAda} {
		if _, err := pool.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, person, user); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, hidden, other); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []struct{ id, owner uuid.UUID }{{visible, user}, {hidden, other}} {
		if _, err := pool.Exec(ctx, `INSERT INTO person_aliases VALUES ($1,$2,'private alias')`, alias.id, alias.owner); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresPersons{DB: pool}
	candidates, err := store.Candidates(ctx, user, "private alias")
	if err != nil || len(candidates) != 1 || candidates[0] != visible {
		t.Fatal("private alias leaked or failed")
	}
	candidates, err = store.Candidates(ctx, user, "Ada")
	if err != nil || len(candidates) != 2 {
		t.Fatal("ambiguous first name was guessed")
	}
	candidates, err = store.Candidates(ctx, user, "Hidden Smith")
	if err != nil || len(candidates) != 0 {
		t.Fatal("inaccessible Person leaked")
	}
	candidates, err = store.Candidates(ctx, user, "Sm")
	if err != nil || len(candidates) != 0 {
		t.Fatal("substring was matched as identity")
	}
	for _, tc := range []struct {
		user uuid.UUID
		name string
		id   uuid.UUID
		want bool
	}{
		{user, "Ada", thirdAda, true}, // ID selection is not capped by the two-candidate preview list
		{user, "private alias", visible, true},
		{user, "private alias", hidden, false},
		{user, "Hidden Smith", hidden, false},
		{other, "private alias", hidden, true},
		{user, "Sm", visible, false},
	} {
		permitted, err := store.CanSelect(ctx, tc.user, tc.name, tc.id)
		if err != nil || permitted != tc.want {
			t.Fatal("Person selection ignored current permissions, name, or private alias", err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, visible, user); err != nil {
		t.Fatal(err)
	}
	if permitted, err := store.CanSelect(ctx, user, "private alias", visible); err != nil || permitted {
		t.Fatal("permission revocation did not invalidate a reviewed Person", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, visible, user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM person_aliases WHERE person_id=$1 AND user_id=$2`, visible, user); err != nil {
		t.Fatal(err)
	}
	if permitted, err := store.CanSelect(ctx, user, "private alias", visible); err != nil || permitted {
		t.Fatal("private alias revocation did not invalidate reviewed name", err)
	}
}
