package persons

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresPrivateSelfDerivationAndRevocation(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid, user_id uuid, PRIMARY KEY (person_id,user_id))`,
		`CREATE TEMP TABLE user_person_relationships (user_id uuid, person_id uuid, relationship text, PRIMARY KEY (user_id,person_id))`,
		`CREATE TEMP TABLE user_self_persons (user_id uuid PRIMARY KEY, person_id uuid, updated_at timestamptz DEFAULT now())`,
		`CREATE TEMP TABLE person_person_relationships (from_person_id uuid, to_person_id uuid, relationship text, PRIMARY KEY (from_person_id,to_person_id))`,
		`CREATE TEMP TABLE person_aliases (user_id uuid, person_id uuid, alias text)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, self, wife, stranger := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, sql := range []string{
		`INSERT INTO persons VALUES ('` + self.String() + `'),('` + wife.String() + `'),('` + stranger.String() + `')`,
		`INSERT INTO person_permissions VALUES ('` + self.String() + `','` + user.String() + `'),('` + wife.String() + `','` + user.String() + `'),('` + wife.String() + `','` + other.String() + `'),('` + stranger.String() + `','` + other.String() + `')`,
		`INSERT INTO person_person_relationships VALUES ('` + self.String() + `','` + wife.String() + `','wife')`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(db)
	if err := store.SetSelf(ctx, user, stranger); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unauthorized self accepted: %v", err)
	}
	if err := store.SetSelf(ctx, user, self); err != nil {
		t.Fatal(err)
	}
	read := func(userID uuid.UUID, id uuid.UUID) Person {
		t.Helper()
		people := []Person{{ID: id}}
		if err := store.loadContext(ctx, userID, people); err != nil {
			t.Fatal(err)
		}
		return people[0]
	}
	if got := read(user, wife); got.DerivedRelationshipToYou != "wife" || got.RelationshipToYou != "" {
		t.Fatalf("one-hop relationship missing: %+v", got)
	}
	if got := read(other, wife); got.DerivedRelationshipToYou != "" {
		t.Fatalf("another user inherited context: %+v", got)
	}
	if got := read(user, self); !got.IsSelf {
		t.Fatalf("explicit self not visible: %+v", got)
	}
	if err := store.SetRelationshipToYou(ctx, user, wife, "sister"); err != nil {
		t.Fatal(err)
	}
	if got := read(user, wife); got.RelationshipToYou != "sister" || got.DerivedRelationshipToYou != "wife" {
		t.Fatalf("explicit choice overwritten: %+v", got)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, self); err != nil {
		t.Fatal(err)
	}
	if got := read(user, wife); got.DerivedRelationshipToYou != "" || got.RelationshipToYou != "sister" {
		t.Fatalf("revocation leaked derived edge: %+v", got)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, self, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_person_relationships`); err != nil {
		t.Fatal(err)
	}
	if got := read(user, wife); got.DerivedRelationshipToYou != "" {
		t.Fatalf("deleted edge still derived: %+v", got)
	}
	if err := store.ClearSelf(ctx, user, self); err != nil {
		t.Fatal(err)
	}
	if got := read(user, self); got.IsSelf {
		t.Fatalf("self marker not cleared: %+v", got)
	}
}
