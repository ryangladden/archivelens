package discovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPostgresFirstMetadataWindowChecksWholeOrderBeforeCommit(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents(id uuid PRIMARY KEY,title text NOT NULL,document_type text NOT NULL,document_date date,document_date_precision text,updated_at timestamptz NOT NULL,upload_state text NOT NULL,medium text NOT NULL)`,
		`CREATE TABLE document_permissions(document_id uuid NOT NULL,user_id uuid NOT NULL,PRIMARY KEY(document_id,user_id))`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	refs := privateTestWindowRefs(user)
	for _, ref := range refs.items {
		if _, err := db.Exec(ctx, `INSERT INTO documents(id,title,document_type,updated_at,upload_state,medium)
    VALUES ($1,'fixture title','letter',$2,'uploaded','visual')`, ref.documentID, ref.documentRevision); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, ref.documentID, user); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	plan := AutomaticCriteriaPlan{Query: "letters", DocumentTypes: []string{"letter"}}
	first, err := store.createCheckedMetadataWindow(ctx, refs, plan, 1)
	if err != nil || len(first.first.refs) != 1 || first.first.refs[0].documentID != refs.items[0].documentID || first.first.refs[0].metadataDigest != ([32]byte{}) || len(first.first.metadata) != 1 || first.first.metadata[0].DocumentID != refs.items[0].documentID || first.first.metadata[0].Title != "fixture title" || len(first.first.metadata[0].People) != 0 || first.first.end != 1 || len(first.nextTicket) != 43 {
		t.Fatal("first slice not bound to checked whole order", first, err)
	}
	if serialized, err := json.Marshal(first); err != nil || string(serialized) != "{}" {
		t.Fatal("private first-page metadata serialized", string(serialized), err)
	}
	next, err := store.readCurrentDocumentSlice(ctx, user, first.nextTicket)
	if err != nil || len(next.refs) != 1 || next.refs[0].documentID != refs.items[1].documentID || len(next.metadata) != 1 || next.metadata[0].DocumentID != refs.items[1].documentID {
		t.Fatal("next cursor lost checked order", next, err)
	}
	assertNoNewWindow := func(label string) {
		t.Helper()
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, user).Scan(&count); err != nil || count != 1 {
			t.Fatal(label, "failed creation committed a window or evicted the old one", count, err)
		}
		if _, err := store.Lookup(ctx, user, first.nextTicket); err != nil {
			t.Fatal(label, "failed creation invalidated prior cursor", err)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, refs.items[1].documentID, user); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.createCheckedMetadataWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.first.refs) != 0 || len(stale.first.metadata) != 0 || stale.nextTicket != "" {
		t.Fatal("revoked later ordinal was stored at first-page creation", stale, err)
	}
	assertNoNewWindow("revocation")
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, refs.items[1].documentID, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET document_type='journal' WHERE id=$1`, refs.items[1].documentID); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.createCheckedMetadataWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.first.refs) != 0 || stale.nextTicket != "" {
		t.Fatal("metadata drift in later ordinal was stored", stale, err)
	}
	assertNoNewWindow("metadata")
	if _, err := db.Exec(ctx, `UPDATE documents SET document_type='letter' WHERE id=$1`, refs.items[1].documentID); err != nil {
		t.Fatal(err)
	}
	wrongType := plan
	wrongType.DocumentTypes = []string{"journal"}
	if stale, err := store.createCheckedMetadataWindow(ctx, refs, wrongType, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.first.refs) != 0 || stale.nextTicket != "" {
		t.Fatal("current metadata matched saved refs but not requested type", stale, err)
	}
	assertNoNewWindow("requested type")
	strict := plan
	strict.Query = "letters only before 1900"
	strict.Date = &DateIntent{Hard: true, Before: func() *string { s := "1900"; return &s }()}
	if stale, err := store.createCheckedMetadataWindow(ctx, refs, strict, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.first.refs) != 0 || stale.nextTicket != "" {
		t.Fatal("unknown date was treated as an eligible hard date", stale, err)
	}
	assertNoNewWindow("hard date")
	strict.Query = "letters before 1900"
	if unsupported, err := store.createCheckedMetadataWindow(ctx, refs, strict, 1); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(unsupported.first.refs) != 0 {
		t.Fatal("uncued hard date was accepted at window creation", unsupported, err)
	}
	assertNoNewWindow("uncued date")
	refs.taxonomyDependent = true
	taxonomy := plan
	taxonomy.Themes = []AutomaticTaxonomyCriterion{{Label: "test"}}
	if unchecked, err := store.createCheckedMetadataWindow(ctx, refs, taxonomy, 1); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(unchecked.first.refs) != 0 || unchecked.nextTicket != "" {
		t.Fatal("unchecked taxonomy rank yielded first page", unchecked, err)
	}
	assertNoNewWindow("taxonomy")
	refs.taxonomyDependent = false
	for _, unsupported := range []AutomaticCriteriaPlan{
		func() AutomaticCriteriaPlan { p := plan; p.Unserved = []string{"unsupported_clause"}; return p }(),
		func() AutomaticCriteriaPlan { p := plan; p.ScopeLimited = true; return p }(),
	} {
		if partial, err := store.createCheckedMetadataWindow(ctx, refs, unsupported, 1); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(partial.first.refs) != 0 || partial.nextTicket != "" {
			t.Fatal("unserved intent silently produced a metadata window", partial, err)
		}
		assertNoNewWindow("unserved intent")
	}
}
