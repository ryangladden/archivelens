package discovery

import (
	"testing"

	"github.com/google/uuid"
)

func TestStructuredDateCandidatesApplyHardBoundsBeforeSourceLimits(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user := uuid.New()
	old, day, year, missing := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'letter','uploaded','visual','2026-01-01','1969-12-31'),($2,'letter','uploaded','visual','2026-02-01','1970-01-01'),($3,'letter','uploaded','visual','2026-03-01','1975-01-01'),($4,'letter','uploaded','visual','2026-04-01',NULL)`, []any{old, day, year, missing}},
		{`INSERT INTO document_permissions VALUES ($1,$5),($2,$5),($3,$5),($4,$5)`, []any{old, day, year, missing, user}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresStructuredCandidates{DB: db}
	boundary := "1970"
	for _, test := range []struct {
		intent DateIntent
		want   []uuid.UUID
	}{
		{DateIntent{Before: &boundary, Hard: true}, []uuid.UUID{old}},
		{DateIntent{After: &boundary, Hard: true}, []uuid.UUID{year}},
		{DateIntent{Before: &boundary}, []uuid.UUID{missing, year, day, old}}, // soft never excludes missing-date alternatives
	} {
		got, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{Date: &test.intent})
		if err != nil || len(got.Items) != len(test.want) {
			t.Fatalf("date candidates: %v %+v", err, got)
		}
		for i, id := range test.want {
			if got.Items[i] != id {
				t.Fatalf("date precision/order failed: %+v", got)
			}
		}
	}
	// Other criteria still cannot bypass an explicit hard exclusion.
	got, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{DocumentType: "letter", Date: &DateIntent{Before: &boundary, Hard: true}})
	if err != nil || len(got.Items) != 1 || got.Items[0] != old {
		t.Fatalf("type bypassed hard date: %v %+v", err, got)
	}
}
