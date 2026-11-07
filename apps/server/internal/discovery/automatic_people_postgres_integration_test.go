package discovery

import (
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticPeopleUseOnlyCurrentPermittedNamesAndPrivateAliases(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, other := uuid.New(), uuid.New()
	first, last, alias, foreignAlias, hidden, plural := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO persons VALUES ($1,'William','First'),($2,'Ada','William'),($3,'Bea','Jones'),($4,'Cy','Smith'),($5,'William','Hidden'),($6,'Williams','Person')`, []any{first, last, alias, foreignAlias, hidden, plural}},
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$2),($7,$8)`, []any{first, user, last, alias, foreignAlias, plural, hidden, other}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'William'),($1,$2,'William'),($3,$4,'William'),($1,$5,'Billy')`, []any{user, alias, other, foreignAlias, first}},
	} {
		if _, err := db.Exec(ctx, item.query, item.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresAutomaticPeople{DB: db}
	got, err := store.ByName(ctx, user, "WiLlIaM")
	if err != nil || got.Limited || len(got.People) != 3 {
		t.Fatalf("first/last/private alias OR lost or leaked: %+v %v", got, err)
	}
	seen := map[uuid.UUID]string{}
	for _, person := range got.People {
		seen[person.ID] = person.MatchedBy
	}
	if seen[first] != "first_name" || seen[last] != "last_name" || seen[alias] != "private_alias" ||
		seen[foreignAlias] != "" || seen[hidden] != "" || seen[plural] != "" {
		t.Fatalf("wrong user's alias, substring, or inaccessible Person matched: %+v", seen)
	}
	got, err = store.ByName(ctx, user, "Billy")
	if err != nil || len(got.People) != 1 || got.People[0].ID != first || got.People[0].MatchedBy != "private_alias" {
		t.Fatalf("owner nickname alias not included: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1 AND person_id=$2`, user, alias); err != nil {
		t.Fatal(err)
	}
	got, err = store.ByName(ctx, user, "William")
	if err != nil || len(got.People) != 2 {
		t.Fatalf("revoked private alias survived next read: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, first); err != nil {
		t.Fatal(err)
	}
	got, err = store.ByName(ctx, user, "William")
	if err != nil || len(got.People) != 1 || got.People[0].ID != last {
		t.Fatalf("revoked Person leaked: %+v %v", got, err)
	}
}

func TestAutomaticRelationshipPeopleHonorDirectPrecedenceSelfAndRevocation(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, other, self, direct, derived, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO persons VALUES ($1,'Self',''),($2,'Direct',''),($3,'Derived',''),($4,'Hidden','')`, []any{self, direct, derived, hidden}},
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$6)`, []any{self, user, direct, derived, hidden, other}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'grandfather'),($1,$3,'grandfather'),($1,$4,'grandfather')`, []any{self, direct, derived, hidden}},
		{`INSERT INTO user_person_relationships VALUES ($1,$2,'grandfather'),($3,$4,'grandfather'),($1,$5,'wife')`, []any{user, direct, other, derived, derived}},
	} {
		if _, err := db.Exec(ctx, item.query, item.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresAutomaticPeople{DB: db}
	got, err := store.ByUserRelationship(ctx, user, "grandfather")
	if err != nil || got.Limited || len(got.People) != 1 || got.People[0].ID != direct || got.People[0].MatchedBy != "direct_relationship" {
		t.Fatalf("private direct label did not override conflicting edge or other user's label: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, user, derived); err != nil {
		t.Fatal(err)
	}
	got, err = store.ByUserRelationship(ctx, user, "grandfather")
	if err != nil || len(got.People) != 2 {
		t.Fatalf("missing permitted derived Person: %+v %v", got, err)
	}
	seen := map[uuid.UUID]string{}
	for _, p := range got.People {
		seen[p.ID] = p.MatchedBy
	}
	if seen[direct] != "direct_relationship" || seen[derived] != "self_edge" || seen[hidden] != "" {
		t.Fatalf("direct/derived scope crossed: %+v", seen)
	}
	got, err = store.ByUserRelationship(ctx, user, "family")
	if err != nil || len(got.People) != 2 {
		t.Fatalf("versioned family did not include both grandparents: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, self); err != nil {
		t.Fatal(err)
	}
	got, err = store.ByUserRelationship(ctx, user, "grandfather")
	if err != nil || len(got.People) != 1 || got.People[0].ID != direct {
		t.Fatalf("revoked self still supplied an edge: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, direct); err != nil {
		t.Fatal(err)
	}
	got, err = store.ByUserRelationship(ctx, user, "grandfather")
	if err != nil || len(got.People) != 0 {
		t.Fatalf("revoked direct target leaked: %+v %v", got, err)
	}
	if _, err = store.ByUserRelationship(ctx, user, "grandpa"); err != ErrInvalidAutomaticPeople {
		t.Fatal("uncanonical worker value reached SQL", err)
	}
}

func TestAutomaticPeopleOverflowIsExplicitBeforeClaimingAllMatches(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user := uuid.New()
	for i := 0; i < MaxAutomaticPeoplePerCriterion+1; i++ {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO persons VALUES ($1,'William','Test')`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, id, user); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (PostgresAutomaticPeople{DB: db}).ByName(ctx, user, "William")
	if err != nil || !got.Limited || len(got.People) != MaxAutomaticPeoplePerCriterion {
		t.Fatalf("65th permitted Person silently lost: %+v %v", got, err)
	}
}
