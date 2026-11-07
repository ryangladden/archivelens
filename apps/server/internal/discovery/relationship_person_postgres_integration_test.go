package discovery

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRelationshipCandidateUsesCurrentSelfEdgeAndBothPermissions(t *testing.T) {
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
		`CREATE TEMP TABLE user_person_relationships (user_id uuid,person_id uuid,relationship person_relationship_type, PRIMARY KEY (user_id,person_id))`,
		`CREATE TEMP TABLE person_person_relationships (from_person_id uuid, to_person_id uuid, relationship person_relationship_type)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, self, wife, second := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Ryan','Gladden'),($2,'Ada','Smith'),($3,'Bea','Jones')`, []any{self, wife, second}},
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($3,$5)`, []any{self, user, wife, second, other}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'wife')`, []any{self, wife}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresPersons{DB: db}
	check := func(owner uuid.UUID, status string, id uuid.UUID) {
		t.Helper()
		result, err := store.RelationshipPerson(ctx, owner, "wife", "my wife")
		if err != nil || result == nil || result.Status != status || (id == uuid.Nil && result.PersonID != nil) || (id != uuid.Nil && (result.PersonID == nil || *result.PersonID != id)) {
			t.Fatalf("unexpected scoped candidate %s: %v %+v", status, err, result)
		}
	}
	check(user, "resolved", wife)
	check(other, "unresolved", uuid.Nil)
	if _, err := db.Exec(ctx, `INSERT INTO user_person_relationships VALUES ($1,$2,'sister')`, user, wife); err != nil {
		t.Fatal(err)
	}
	check(user, "unresolved", uuid.Nil) // explicit private label overrides a conflicting self edge
	label, err := store.RelationshipPerson(ctx, user, "sister", "my sister")
	if err != nil || label.Status != "resolved" || *label.PersonID != wife {
		t.Fatalf("direct label not offered: %v %+v", err, label)
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, user, wife); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'wife')`, self, second); err != nil {
		t.Fatal(err)
	}
	check(user, "ambiguous", uuid.Nil)
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, second, user); err != nil {
		t.Fatal(err)
	}
	check(user, "resolved", wife)
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, self, user); err != nil {
		t.Fatal(err)
	}
	check(user, "unresolved", uuid.Nil)
	if _, err := db.Exec(ctx, `INSERT INTO user_person_relationships VALUES ($1,$2,'wife')`, user, wife); err != nil {
		t.Fatal(err)
	}
	check(user, "resolved", wife) // direct selection does not require a self designation
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, wife, user); err != nil {
		t.Fatal(err)
	}
	check(user, "unresolved", uuid.Nil)
}
