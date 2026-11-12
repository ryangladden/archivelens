package discovery

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestPostgresWindowDocumentSliceChecksAccessAndRevisionInOneReadSnapshot(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,title text NOT NULL,document_type text NOT NULL,document_date date,document_date_precision text,updated_at timestamptz NOT NULL,upload_state text NOT NULL,medium text NOT NULL)`,
		`CREATE TABLE document_permissions (document_id uuid NOT NULL,user_id uuid NOT NULL,PRIMARY KEY(document_id,user_id))`,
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
	for _, ref := range refs.items {
		if _, err := db.Exec(ctx, `INSERT INTO documents (id,title,document_type,updated_at,upload_state,medium) VALUES ($1,'fixture title','letter',$2,'uploaded','visual')`, ref.documentID, ref.documentRevision); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, ref.documentID, user); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	ticket, err := store.Create(ctx, refs, privateTestPlan(), 1)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := store.readCurrentDocumentSlice(ctx, user, ticket)
	if err != nil || len(checked.refs) != 1 || checked.refs[0].documentID != refs.items[1].documentID || checked.consumed != 1 || checked.end != 2 {
		t.Fatal("owner's current page-two document was not checked", checked, err)
	}
	if foreign, err := store.readCurrentDocumentSlice(ctx, other, ticket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(foreign.refs) != 0 {
		t.Fatal("other user read document references from a stolen ticket", foreign, err)
	}
	window, err := store.Lookup(ctx, user, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET person_dependent=true WHERE id=$1`, window.id); err != nil {
		t.Fatal(err)
	}
	if refused, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(refused.refs) != 0 {
		t.Fatal("document-only reader accepted Person-dependent rank", refused, err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET person_dependent=false,taxonomy_dependent=true WHERE id=$1`, window.id); err != nil {
		t.Fatal(err)
	}
	if refused, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(refused.refs) != 0 {
		t.Fatal("document-only reader accepted taxonomy-dependent rank", refused, err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_dependent=false,candidate_limited=true WHERE id=$1`, window.id); err != nil {
		t.Fatal(err)
	}
	if refused, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(refused.refs) != 0 {
		t.Fatal("document-only reader accepted capped retrieval", refused, err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET candidate_limited=false,structured_status='failed' WHERE id=$1`, window.id); err != nil {
		t.Fatal(err)
	}
	if refused, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(refused.refs) != 0 {
		t.Fatal("document-only reader accepted failed retrieval lane", refused, err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET structured_status='ok' WHERE id=$1`, window.id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_window_items SET best_segment_id=$2,excerpt_status='checked_ann' WHERE window_id=$1 AND ordinal=1`, window.id, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if refused, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(refused.refs) != 0 {
		t.Fatal("document-only reader accepted unchecked ANN excerpt", refused, err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_window_items SET best_segment_id=NULL,excerpt_status='metadata_only' WHERE window_id=$1 AND ordinal=1`, window.id); err != nil {
		t.Fatal(err)
	}
	// The cursor lookup fixes the repeatable-read snapshot. A revocation
	// committed by another connection after that point cannot retract it,
	// but the NEXT read must observe the revocation.
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	inFlightWindow, err := store.lookupWindowTx(ctx, tx, user, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, refs.items[1].documentID, user); err != nil {
		t.Fatal(err)
	}
	inFlight, err := checkCurrentDocumentSliceTx(ctx, tx, inFlightWindow, store.FingerprintKey, nil)
	if err != nil || len(inFlight.refs) != 1 {
		t.Fatal("revocation corrupted prior consistent snapshot", inFlight, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("revoked second-page document yielded partial references", stale, err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, refs.items[1].documentID, user); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []struct{ sql, reset string }{
		{`UPDATE documents SET title='changed' WHERE id=$1`, `UPDATE documents SET title='fixture title' WHERE id=$1`},
		{`UPDATE documents SET document_type='journal' WHERE id=$1`, `UPDATE documents SET document_type='letter' WHERE id=$1`},
		{`UPDATE documents SET document_date='1900-01-01',document_date_precision='year' WHERE id=$1`, `UPDATE documents SET document_date=NULL,document_date_precision=NULL WHERE id=$1`},
	} {
		if _, err = db.Exec(ctx, mutation.sql, refs.items[1].documentID); err != nil {
			t.Fatal(err)
		}
		if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
			t.Fatal("metadata changed without updated_at but stale rank was accepted", mutation.sql, stale, err)
		}
		if _, err = db.Exec(ctx, mutation.reset, refs.items[1].documentID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, refs.items[0].documentID, user); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("revoked earlier ordinal retained old page-two order", stale, err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, refs.items[0].documentID, user); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE documents SET document_type='journal' WHERE id=$1`, refs.items[0].documentID); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("earlier ordinal metadata changed without timestamp but page two survived", stale, err)
	}
	if _, err = db.Exec(ctx, `UPDATE documents SET document_type='letter' WHERE id=$1`, refs.items[0].documentID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE documents SET updated_at=updated_at+interval '1 second' WHERE id=$1`, refs.items[1].documentID); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("changed document revision was accepted as old rank", stale, err)
	}
	if _, err = db.Exec(ctx, `UPDATE documents SET updated_at=$2,medium='audio' WHERE id=$1`, refs.items[1].documentID, refs.items[1].documentRevision); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("changed medium survived permission scoped read", stale, err)
	}
	if _, err = db.Exec(ctx, `UPDATE documents SET medium='visual',upload_state='pending' WHERE id=$1`, refs.items[1].documentID); err != nil {
		t.Fatal(err)
	}
	if stale, err := store.readCurrentDocumentSlice(ctx, user, ticket); !errors.Is(err, ErrStructuredEvidenceChanged) || len(stale.refs) != 0 {
		t.Fatal("pending document passed uploaded-only page read", stale, err)
	}
}
