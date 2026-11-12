package discovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestPostgresCheckedMetadataCursorRepeatsAndRejectsRevocation(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents(id uuid PRIMARY KEY,title text NOT NULL,document_type text NOT NULL,document_date date,document_date_precision text,updated_at timestamptz NOT NULL,upload_state text NOT NULL,medium text NOT NULL)`,
		`CREATE TABLE document_permissions(document_id uuid NOT NULL,user_id uuid NOT NULL,PRIMARY KEY(document_id,user_id))`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1),($2)`, user, other); err != nil {
		t.Fatal(err)
	}
	refs := privateTestWindowRefs(user)
	id := uuid.New()
	refs.items = append(refs.items, automaticWindowItemRef{documentID: id, documentRevision: refs.items[0].documentRevision,
		metadataDigest: metadataSnapshotDigest(StructuredEvidence{DocumentID: id, Title: "fixture title", DocumentType: "letter"}), excerptStatus: "metadata_only"})
	for _, ref := range refs.items {
		if _, err := db.Exec(ctx, `INSERT INTO documents(id,title,document_type,updated_at,upload_state,medium)
   VALUES($1,'fixture title','letter',$2,'uploaded','visual')`, ref.documentID, ref.documentRevision); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, ref.documentID, user); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	first, err := store.createCheckedMetadataWindow(ctx, refs, AutomaticCriteriaPlan{Query: "letters", DocumentTypes: []string{"letter"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var stored int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&stored); err != nil || stored != 2 {
		t.Fatal("future hashes were not persisted at bounded creation", stored, err)
	}
	type reading struct {
		page automaticCheckedMetadataPage
		err  error
	}
	results := make([]reading, 5)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index].page, results[index].err = store.readCurrentMetadataPage(ctx, user, first.nextTicket)
		}(i)
	}
	wg.Wait()
	next := results[0].page.nextTicket
	for _, result := range results {
		if result.err != nil || len(result.page.slice.refs) != 1 || result.page.slice.refs[0].documentID != refs.items[1].documentID || len(result.page.slice.metadata) != 1 || result.page.slice.metadata[0].Title != "fixture title" || result.page.slice.metadata[0].DocumentID != refs.items[1].documentID || len(result.page.slice.metadata[0].People) != 0 || len(next) != 43 || result.page.nextTicket != next {
			t.Fatal("parallel repeat changed cursor position or exposed another page", result, next)
		}
	}
	if serialized, err := json.Marshal(results[0].page); err != nil || string(serialized) != "{}" {
		t.Fatal("private cursor metadata serialized", string(serialized), err)
	}
	if denied, err := store.readCurrentMetadataPage(ctx, other, first.nextTicket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(denied.slice.refs) != 0 || len(denied.slice.metadata) != 0 {
		t.Fatal("foreign owner read a checked cursor", denied, err)
	}
	final, err := store.readCurrentMetadataPage(ctx, user, next)
	if err != nil || len(final.slice.refs) != 1 || final.slice.refs[0].documentID != refs.items[2].documentID || final.nextTicket != "" {
		t.Fatal("bounded last ordinal did not end", final, err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&stored); err != nil || stored != 2 {
		t.Fatal("replays wrote cursor hashes", stored, err)
	}
	var oldHash []byte
	if err = db.QueryRow(ctx, `UPDATE discovery_result_window_cursors SET token_hash=decode(repeat('ab',32),'hex')
  WHERE consumed=2 RETURNING token_hash`).Scan(&oldHash); err != nil {
		t.Fatal(err)
	}
	if hidden, err := store.readCurrentMetadataPage(ctx, user, first.nextTicket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(hidden.slice.refs) != 0 || hidden.nextTicket != "" {
		t.Fatal("altered future hash yielded document refs or another token", hidden, err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, refs.items[0].documentID, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE FUNCTION reject_window_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'test deletion failure'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE TRIGGER reject_window_delete BEFORE DELETE ON discovery_result_windows
		FOR EACH ROW EXECUTE FUNCTION reject_window_delete()`); err != nil {
		t.Fatal(err)
	}
	if withheld, err := store.readCurrentMetadataPage(ctx, user, first.nextTicket); err == nil || errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.slice.refs) != 0 || len(withheld.slice.metadata) != 0 || withheld.nextTicket != "" {
		t.Fatal("failed durable invalidation disclosed refs or claimed a completed restart", withheld, err)
	}
	if _, err := db.Exec(ctx, `DROP TRIGGER reject_window_delete ON discovery_result_windows`); err != nil {
		t.Fatal(err)
	}
	if hidden, err := store.readCurrentMetadataPage(ctx, user, first.nextTicket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(hidden.slice.refs) != 0 || len(hidden.slice.metadata) != 0 || hidden.nextTicket != "" {
		t.Fatal("revoked earlier ordinal yielded stale next ticket", hidden, err)
	}
	for _, table := range []string{"discovery_result_windows", "discovery_result_window_items", "discovery_result_window_cursors"} {
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatal("revoked window did not cascade its old positions", table, count, err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, refs.items[0].documentID, user); err != nil {
		t.Fatal(err)
	}
	if resurrected, err := store.readCurrentMetadataPage(ctx, user, first.nextTicket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(resurrected.slice.metadata) != 0 || resurrected.nextTicket != "" {
		t.Fatal("restored access reopened an invalidated old rank", resurrected, err)
	}
	fresh, err := store.createCheckedMetadataWindow(ctx, refs, AutomaticCriteriaPlan{Query: "letters", DocumentTypes: []string{"letter"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET title='later change' WHERE id=$1`, refs.items[2].documentID); err != nil {
		t.Fatal(err)
	}
	if invalid, err := store.readCurrentMetadataPage(ctx, user, fresh.nextTicket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(invalid.slice.refs) != 0 || len(invalid.slice.metadata) != 0 || invalid.nextTicket != "" {
		t.Fatal("changed later metadata leaked a page or kept rank", invalid, err)
	}
	if _, err := db.Exec(ctx, `UPDATE documents SET title='fixture title' WHERE id=$1`, refs.items[2].documentID); err != nil {
		t.Fatal(err)
	}
	if resurrected, err := store.readCurrentMetadataPage(ctx, user, fresh.nextTicket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(resurrected.slice.metadata) != 0 || resurrected.nextTicket != "" {
		t.Fatal("restored metadata reopened an invalidated old rank", resurrected, err)
	}
}
