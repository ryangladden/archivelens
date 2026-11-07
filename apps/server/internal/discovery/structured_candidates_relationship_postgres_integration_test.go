package discovery

import (
	"testing"

	"github.com/google/uuid"
)

func TestStructuredCandidateRelationshipClassAndMentionDirection(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, other, self, author, otherAuthor, mention := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first, second := uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2)`, []any{self, user, author, otherAuthor, mention}},
		{`INSERT INTO persons VALUES ($1,'Self',''),($2,'Author',''),($3,'Other',''),($4,'Mention','')`, []any{self, author, otherAuthor, mention}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO documents VALUES ($1,'letter','uploaded','visual','2026-01-01'),($2,'letter','uploaded','visual','2026-02-01')`, []any{first, second}},
		{`INSERT INTO document_permissions VALUES ($1,$3),($2,$3)`, []any{first, second, user}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author'),($1,$3,'mention'),($4,$5,'author'),($4,$3,'mention')`, []any{first, author, mention, second, otherAuthor}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'wife'),($1,$3,'daughter'),($2,$3,'sister'),($4,$3,'sister'),($3,$1,'mother')`, []any{self, author, mention, otherAuthor}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresStructuredCandidates{DB: db}
	for _, test := range []struct {
		q    StructuredCandidateQuery
		want []uuid.UUID
	}{
		{StructuredCandidateQuery{AuthorRelationship: "family", RelationshipClassVersion: RelationshipClassVersion}, []uuid.UUID{first}},
		{StructuredCandidateQuery{MentionRelationshipToUser: "daughter"}, []uuid.UUID{second, first}},
		{StructuredCandidateQuery{MentionRelationshipToUser: "family", RelationshipClassVersion: RelationshipClassVersion}, []uuid.UUID{second, first}},
		{StructuredCandidateQuery{MentionRelationshipToUser: "mother"}, nil}, // reverse edge is not a match
		{StructuredCandidateQuery{MentionRelationshipToAuthor: "sister"}, []uuid.UUID{second, first}},
		{StructuredCandidateQuery{AuthorID: author, AuthorName: "Author", MentionRelationshipToAuthor: "sister"}, []uuid.UUID{first}}, // must be THIS author, not the other document's author
	} {
		result, err := store.FindStructuredCandidates(ctx, user, test.q)
		if err != nil || len(result.Items) != len(test.want) {
			t.Fatalf("incorrect relationship candidates for %+v: %v %+v", test.q, err, result)
		}
		for i, id := range test.want {
			if result.Items[i] != id {
				t.Fatalf("wrong role/direction/order for %+v: %+v", test.q, result)
			}
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO user_person_relationships VALUES ($1,$2,'sister'),($3,$4,'wife'),($1,$5,'mother')`, user, author, other, otherAuthor, mention); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		q    StructuredCandidateQuery
		want []uuid.UUID
	}{
		{StructuredCandidateQuery{AuthorRelationship: "wife"}, nil}, // explicit sister overrides self's wife edge
		{StructuredCandidateQuery{AuthorRelationship: "sister"}, []uuid.UUID{first}},
		{StructuredCandidateQuery{MentionRelationshipToUser: "daughter"}, nil},
		{StructuredCandidateQuery{MentionRelationshipToUser: "mother"}, []uuid.UUID{second, first}},
	} {
		got, err := store.FindStructuredCandidates(ctx, user, test.q)
		if err != nil || len(got.Items) != len(test.want) {
			t.Fatalf("direct relationship scope/precedence: %+v %+v %v", test.q, got, err)
		}
		for index, id := range test.want {
			if got.Items[index] != id {
				t.Fatalf("private relationship from another user or conflicting self edge leaked: %+v", got)
			}
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_person_relationships`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, mention, user); err != nil {
		t.Fatal(err)
	}
	result, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{MentionRelationshipToAuthor: "sister"})
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("revoked mention leaked through author edge: %v %+v", err, result)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, self, user); err != nil {
		t.Fatal(err)
	}
	result, err = store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{AuthorRelationship: "family", RelationshipClassVersion: RelationshipClassVersion})
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("revoked self leaked family author: %v %+v", err, result)
	}
}
