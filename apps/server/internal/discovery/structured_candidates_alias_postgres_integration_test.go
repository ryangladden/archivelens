package discovery

import (
	"testing"

	"github.com/google/uuid"
)

func TestStructuredCandidateSelectedNamesRequireCurrentPrivateAlias(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, other, author, mention, doc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO persons VALUES ($1,'Author',''),($2,'Mention','')`, []any{author, mention}},
		{`INSERT INTO person_permissions VALUES ($1,$3),($2,$3),($1,$4),($2,$4)`, []any{author, mention, user, other}},
		{`INSERT INTO person_aliases VALUES ($1,$2,'Dad'),($1,$3,'Pal')`, []any{user, author, mention}},
		{`INSERT INTO documents VALUES ($1,'letter','uploaded','visual','2026-01-01',NULL)`, []any{doc}},
		{`INSERT INTO document_permissions VALUES ($1,$2),($1,$3)`, []any{doc, user, other}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author'),($1,$3,'mention')`, []any{doc, author, mention}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresStructuredCandidates{DB: db}
	for _, q := range []StructuredCandidateQuery{
		{AuthorID: author, AuthorName: "Dad"},
		{MentionID: mention, MentionName: "Pal"},
	} {
		got, err := store.FindStructuredCandidates(ctx, user, q)
		if err != nil || len(got.Items) != 1 || got.Items[0] != doc {
			t.Fatalf("current private alias did not select document: %v %+v", err, got)
		}
		got, err = store.FindStructuredCandidates(ctx, other, q)
		if err != nil || len(got.Items) != 0 {
			t.Fatalf("another user's private alias leaked: %v %+v", err, got)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_aliases WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	for _, q := range []StructuredCandidateQuery{{AuthorID: author, AuthorName: "Dad"}, {MentionID: mention, MentionName: "Pal"}} {
		got, err := store.FindStructuredCandidates(ctx, user, q)
		if err != nil || len(got.Items) != 0 {
			t.Fatalf("revoked alias still resolved: %v %+v", err, got)
		}
	}
	got, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{AuthorID: author, AuthorName: "Author"})
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("canonical name was incorrectly revoked: %v %+v", err, got)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, author); err != nil {
		t.Fatal(err)
	}
	got, err = store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{AuthorID: author, AuthorName: "Author"})
	if err != nil || len(got.Items) != 0 {
		t.Fatalf("revoked Person still resolved: %v %+v", err, got)
	}
}
