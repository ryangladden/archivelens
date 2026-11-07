package discovery

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func candidateTestDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	return candidateTestDBWithTracer(t, nil)
}

func candidateTestDBWithTracer(t *testing.T, tracer pgx.QueryTracer) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	t.Cleanup(cancel)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = tracer
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	for _, sql := range []string{
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,document_type text,upload_state text,medium text,updated_at timestamptz,document_date date,document_date_precision text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY,first_name text,last_name text)`,
		`CREATE TEMP TABLE person_aliases (user_id uuid,person_id uuid,alias text)`,
		`CREATE TEMP TABLE persons_documents (document_id uuid,person_id uuid,role person_document_role)`,
		`CREATE TEMP TABLE user_self_persons (user_id uuid PRIMARY KEY,person_id uuid)`,
		`CREATE TEMP TABLE user_person_relationships (user_id uuid,person_id uuid,relationship person_relationship_type, PRIMARY KEY (user_id,person_id))`,
		`CREATE TEMP TABLE person_person_relationships (from_person_id uuid,to_person_id uuid,relationship person_relationship_type)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, db
}

func TestStructuredCandidatePoolsScopePermissionRoleAndRelationshipBeforeLimit(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, other, self, wife, another, mention, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	authorDoc, generalDoc, hiddenPersonDoc, mentionDoc, otherDoc, audioDoc, pendingDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$7)`, []any{self, user, wife, another, mention, hidden, other}},
		{`INSERT INTO persons VALUES ($1,'Self',''),($2,'Wife',''),($3,'Another',''),($4,'Mention',''),($5,'Hidden','')`, []any{self, wife, another, mention, hidden}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'wife'),($3,$2,'wife')`, []any{self, wife, another}},
		{`INSERT INTO documents VALUES ($1,'letter','uploaded','visual','2026-01-01'),($2,'letter','uploaded','visual','2026-02-01'),($3,'letter','uploaded','visual','2026-03-01'),($4,'journal','uploaded','visual','2026-04-01'),($5,'letter','uploaded','visual','2026-05-01'),($6,'letter','uploaded','audio','2026-06-01'),($7,'letter','pending','visual','2026-07-01')`, []any{authorDoc, generalDoc, hiddenPersonDoc, mentionDoc, otherDoc, audioDoc, pendingDoc}},
		{`INSERT INTO document_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$2),($7,$2),($8,$9)`, []any{authorDoc, user, generalDoc, hiddenPersonDoc, mentionDoc, audioDoc, pendingDoc, otherDoc, other}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author'),($3,$4,'author'),($5,$6,'author'),($7,$8,'mention')`, []any{authorDoc, wife, generalDoc, another, hiddenPersonDoc, hidden, mentionDoc, mention}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresStructuredCandidates{DB: db}
	q := StructuredCandidateQuery{AuthorRelationship: "wife", DocumentType: "letter", MentionID: mention, MentionName: "Mention"}
	got, err := store.FindStructuredCandidates(ctx, user, q)
	if err != nil || len(got.Items) != 4 || got.Items[0] != authorDoc || got.CandidateLimited {
		t.Fatalf("preferred/alternatives were not independently authorized: %v %+v", err, got)
	}
	for _, id := range got.Items {
		if id == otherDoc || id == audioDoc || id == pendingDoc {
			t.Fatal("inaccessible or unprocessed document leaked")
		}
	}
	plural, err := store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{DocumentTypes: []string{"letter", "journal"}})
	if err != nil || len(plural.Items) != 4 || !containsUUID(plural.Items, mentionDoc) || containsUUID(plural.Items, otherDoc) || containsUUID(plural.Items, audioDoc) || containsUUID(plural.Items, pendingDoc) {
		t.Fatalf("reviewed two-type OR failed to scope permission/medium: %+v %v", plural, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO person_person_relationships VALUES ($1,$2,'sister')`, self, another); err != nil {
		t.Fatal(err)
	}
	alternatives := q
	alternatives.AuthorRelationship = ""
	alternatives.AuthorRelationships = []string{"wife", "sister"}
	got, err = store.FindStructuredCandidates(ctx, user, alternatives)
	if err != nil || len(got.Items) != 4 || got.Items[0] != generalDoc || got.Items[1] != authorDoc || containsUUID(got.Items, otherDoc) {
		t.Fatalf("relationship alternatives lost direction, role, or permission: %+v %v", got, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, wife); err != nil {
		t.Fatal(err)
	}
	got, err = store.FindStructuredCandidates(ctx, user, q)
	if err != nil || len(got.Items) != 4 || got.Items[0] != mentionDoc {
		t.Fatalf("revoked author still earned preferred tier: %v %+v", err, got)
	}
	got, err = store.FindStructuredCandidates(ctx, user, StructuredCandidateQuery{AuthorID: wife, AuthorName: "Wife"})
	if err != nil || len(got.Items) != 0 {
		t.Fatal("revoked Person returned author candidates")
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1 AND document_id=$2`, user, authorDoc); err != nil {
		t.Fatal(err)
	}
	got, err = store.FindStructuredCandidates(ctx, user, q)
	if err != nil || len(got.Items) != 3 {
		t.Fatal("revoked document remained a candidate")
	}
}

func TestStructuredCandidateQuotasReserveGeneralAlternativesBeforeSQLLimit(t *testing.T) {
	ctx, db := candidateTestDB(t)
	user, author, other := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, author, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO persons VALUES ($1,'Author','')`, author); err != nil {
		t.Fatal(err)
	}
	preferred := make(map[uuid.UUID]bool)
	general := make(map[uuid.UUID]bool)
	for i := 0; i < 205+110+30; i++ {
		id := uuid.New()
		accessible := i < 205+110
		owner := user
		if !accessible {
			owner = other
		}
		if _, err := db.Exec(ctx, `INSERT INTO documents VALUES ($1,'letter','uploaded','visual',$2)`, id, time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, id, owner); err != nil {
			t.Fatal(err)
		}
		if i < 205 {
			preferred[id] = true
			if _, err := db.Exec(ctx, `INSERT INTO persons_documents VALUES ($1,$2,'author')`, id, author); err != nil {
				t.Fatal(err)
			}
		} else if accessible {
			general[id] = true
		}
	}
	got, err := (PostgresStructuredCandidates{DB: db}).FindStructuredCandidates(ctx, user, StructuredCandidateQuery{AuthorID: author, AuthorName: "Author", DocumentType: "letter"})
	if err != nil || len(got.Items) != MaxStructuredDocuments || !got.CandidateLimited {
		t.Fatalf("candidate window/limit incorrect: %v size=%d", err, len(got.Items))
	}
	for i, id := range got.Items {
		if i < PreferredAuthorDocumentQuota && !preferred[id] || i >= PreferredAuthorDocumentQuota && !general[id] {
			t.Fatalf("preferred document consumed reserved general slot at %d", i)
		}
	}
}
