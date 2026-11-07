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
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date_precision='day' WHERE document_date IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	year1969, year1970, year1971 := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO documents VALUES
		($1,'letter','uploaded','visual','2026-05-01','1969-01-01','year'),
		($2,'letter','uploaded','visual','2026-06-01','1970-01-01','year'),
		($3,'letter','uploaded','visual','2026-07-01','1971-01-01','year')`, year1969, year1970, year1971); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$4),($2,$4),($3,$4)`, year1969, year1970, year1971, user); err != nil {
		t.Fatal(err)
	}
	store := PostgresStructuredCandidates{DB: db}
	boundary := "1970"
	for _, test := range []struct {
		intent DateIntent
		want   []uuid.UUID
	}{
		{DateIntent{Before: &boundary, Hard: true}, []uuid.UUID{year1969, old}},
		{DateIntent{After: &boundary, Hard: true}, []uuid.UUID{year1971, year}},
		{DateIntent{Before: &boundary}, []uuid.UUID{year1971, year1970, year1969, missing, year, day, old}}, // soft never excludes missing-date alternatives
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
	overlap := "1969-10-10"
	straddling, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{Date: &DateIntent{Before: &overlap, Hard: true}})
	if err != nil || len(straddling.Items) != 0 {
		t.Fatalf("partially overlapping stored year passed hard bound: %v %+v", err, straddling)
	}
	// Other criteria still cannot bypass an explicit hard exclusion.
	got, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{DocumentType: "letter", Date: &DateIntent{Before: &boundary, Hard: true}})
	if err != nil || len(got.Items) != 2 || got.Items[0] != year1969 || got.Items[1] != old {
		t.Fatalf("type bypassed hard date: %v %+v", err, got)
	}
}
