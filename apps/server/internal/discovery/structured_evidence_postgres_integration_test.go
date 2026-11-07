package discovery

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestStructuredEvidenceRequiresCurrentDocumentAndPersonPermissions(t *testing.T) {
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
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,title text,document_type text,document_date date,upload_state text,medium text,updated_at timestamptz DEFAULT now(),document_date_precision text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE persons (id uuid PRIMARY KEY,first_name text,last_name text)`,
		`CREATE TEMP TABLE person_permissions (person_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE persons_documents (document_id uuid,person_id uuid,role person_document_role)`,
		`CREATE TEMP TABLE user_self_persons (user_id uuid PRIMARY KEY,person_id uuid)`,
		`CREATE TEMP TABLE user_person_relationships (user_id uuid,person_id uuid,relationship person_relationship_type, PRIMARY KEY (user_id,person_id))`,
		`CREATE TEMP TABLE person_person_relationships (from_person_id uuid,to_person_id uuid,relationship person_relationship_type)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, self, author, secondAuthor, mention, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	visibleDoc, otherDoc, hiddenDoc, pendingDoc, audioDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'Visible','letter','2025-06-12','uploaded','visual'),($2,'Other user','journal',NULL,'uploaded','visual'),($3,'Hidden Person','letter',NULL,'uploaded','visual'),($4,'Pending','letter',NULL,'pending','visual'),($5,'Audio','letter',NULL,'uploaded','audio')`, []any{visibleDoc, otherDoc, hiddenDoc, pendingDoc, audioDoc}},
		{`INSERT INTO document_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$7)`, []any{visibleDoc, user, hiddenDoc, pendingDoc, audioDoc, otherDoc, other}},
		{`INSERT INTO persons VALUES ($1,'My','Self'),($2,'Ada','Author'),($3,'Bea','Second'),($4,'Cy','Mention'),($5,'Hidden','Person')`, []any{self, author, secondAuthor, mention, hidden}},
		{`INSERT INTO person_permissions VALUES ($1,$2),($3,$2),($4,$2),($5,$2),($6,$7)`, []any{self, user, author, secondAuthor, mention, hidden, other}},
		{`INSERT INTO user_self_persons VALUES ($1,$2)`, []any{user, self}},
		{`INSERT INTO persons_documents VALUES ($1,$2,'author'),($1,$3,'author'),($1,$4,'mention'),($5,$6,'author'),($7,$3,'author')`, []any{visibleDoc, author, secondAuthor, mention, hiddenDoc, hidden, otherDoc}},
		{`INSERT INTO person_person_relationships VALUES ($1,$2,'wife'),($2,$3,'wife'),($4,$2,'husband'),($1,$5,'wife')`, []any{self, author, mention, secondAuthor, hidden}},
	} {
		if _, err := db.Exec(ctx, item.sql, item.args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_date_precision='day' WHERE document_date IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	// More hidden associations than the per-document cap must not consume
	// authorized slots or influence the visible truncation flag.
	for i := 0; i < maxStructuredPeoplePerDocument+4; i++ {
		id := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO persons VALUES ($1,'Invisible','Person')`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, id, other); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO persons_documents VALUES ($1,$2,'mention')`, visibleDoc, id); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresStructuredEvidence{DB: db}
	ids := []uuid.UUID{visibleDoc, hiddenDoc, otherDoc, pendingDoc, audioDoc}
	got, err := store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil || len(got) != 2 {
		t.Fatalf("unauthorized/pending/audio document leaked: %v len=%d", err, len(got))
	}
	var visible, private StructuredEvidence
	for _, item := range got {
		if item.DocumentID == visibleDoc {
			visible = item
		} else if item.DocumentID == hiddenDoc {
			private = item
		} else {
			t.Fatal("unexpected document")
		}
	}
	if visible.Title != "Visible" || visible.DocumentDate == nil || visible.DocumentDate.UTC().Format("2006-01-02") != "2025-06-12" || len(visible.People) != 3 || len(visible.Edges) != 2 || visible.PeopleLimited || visible.EdgesLimited {
		t.Fatalf("confirmed evidence missing or cross-joined: %+v", visible)
	}
	if private.DocumentDate != nil || len(private.People) != 0 || len(private.Edges) != 0 {
		t.Fatal("hidden Person or edge leaked through permitted document")
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, got); err != nil {
		t.Fatal("unchanged snapshot rejected", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO user_person_relationships VALUES ($1,$2,'sister')`, user, author); err != nil {
		t.Fatal(err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, got); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("private direct-label change was not rechecked", err)
	}
	changed, err := store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil {
		t.Fatal(err)
	}
	var direct StructuredEvidence
	for _, item := range changed {
		if item.DocumentID == visibleDoc {
			direct = item
		}
	}
	if len(direct.Edges) != 2 || !hasStructuredEdge(direct, "to_user", uuid.Nil, author, "sister") || hasStructuredEdge(direct, "to_user", uuid.Nil, author, "wife") {
		t.Fatalf("direct relationship did not override self edge: %+v", direct.Edges)
	}
	if direct.Edges[1].Scope != "to_user_direct" && direct.Edges[0].Scope != "to_user_direct" {
		t.Fatal("direct user label lost its provenance")
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, user, author); err != nil {
		t.Fatal(err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, changed); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("deleted private direct label was not rechecked", err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET title='Revised',updated_at=updated_at+interval '1 second' WHERE id=$1`, visibleDoc); err != nil {
		t.Fatal(err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, got); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("document revision was not rechecked", err)
	}
	toUser, toAuthor := 0, 0
	for _, edge := range visible.Edges {
		switch edge.Scope {
		case "to_user":
			if edge.FromPersonID != self || edge.ToPersonID != author || edge.Relationship != "wife" {
				t.Fatal("wrong self edge")
			}
			toUser++
		case "to_author":
			if edge.FromPersonID != author || edge.ToPersonID != mention || edge.Relationship != "wife" {
				t.Fatal("reversed or unrelated author edge")
			}
			toAuthor++
		default:
			t.Fatal("unknown edge")
		}
	}
	if toUser != 1 || toAuthor != 1 {
		t.Fatal("missing explicit directed edge")
	}
	for i := 0; i < maxStructuredPeoplePerDocument; i++ {
		personID := uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO persons VALUES ($1,'Permitted','Person')`, personID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO person_permissions VALUES ($1,$2)`, personID, user); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO persons_documents VALUES ($1,$2,'mention')`, visibleDoc, personID); err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range got {
		if item.DocumentID == visibleDoc && (!item.PeopleLimited || len(item.People) != maxStructuredPeoplePerDocument) {
			t.Fatal("authorized association cap was not marked")
		}
	}
	beforePersonRevocation := got
	if _, err := db.Exec(ctx, `DELETE FROM person_permissions WHERE user_id=$1 AND person_id=$2`, user, author); err != nil {
		t.Fatal(err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, beforePersonRevocation); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked Person was not rechecked", err)
	}
	got, err = store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range got {
		if item.DocumentID == visibleDoc {
			for _, person := range item.People {
				if person.PersonID == author {
					t.Fatal("revoked author leaked")
				}
			}
			if len(item.Edges) != 0 {
				t.Fatal("revoked endpoint leaked edge")
			}
		}
	}
	beforeDocumentRevocation := got
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1 AND document_id=$2`, user, visibleDoc); err != nil {
		t.Fatal(err)
	}
	if err := store.RevalidateStructuredEvidence(ctx, user, beforeDocumentRevocation); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked document was not rechecked", err)
	}
	got, err = store.LoadStructuredEvidence(ctx, user, ids)
	if err != nil || len(got) != 1 || got[0].DocumentID != hiddenDoc {
		t.Fatalf("revoked document leaked: %v", err)
	}
	if _, err = store.LoadStructuredEvidence(ctx, user, []uuid.UUID{visibleDoc, visibleDoc}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("duplicate input did not fail closed")
	}
	got, err = store.LoadStructuredEvidence(ctx, other, []uuid.UUID{visibleDoc, hiddenDoc})
	if err != nil || len(got) != 0 {
		t.Fatal("other user retrieved document metadata")
	}
}
