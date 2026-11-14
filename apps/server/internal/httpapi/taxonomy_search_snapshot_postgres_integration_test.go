package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

// An insert trigger pauses the REAL creation transaction only after its
// repeatable-read rank/display checks, and before it can commit or write HTTP.
// A revocation committed after that snapshot cannot rewrite the in-flight
// response; the next checked cursor request must invalidate it.
func TestTaxonomySearchRealHTTPPostgresAfterSnapshotRevocation(t *testing.T) {
	f := realTaxonomyHTTPDB(t)
	f.addDoc(t, 0, "Before revocation", "joy", "family_life", 4)
	f.addDoc(t, 1, "Next page", "joy", "family_life", 5)
	mustExec(t, f, `CREATE FUNCTION pause_taxonomy_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_lock(19274631); PERFORM pg_advisory_unlock(19274631); RETURN NEW; END $$`)
	mustExec(t, f, `CREATE TRIGGER pause_taxonomy_insert BEFORE INSERT ON discovery_result_windows FOR EACH ROW EXECUTE FUNCTION pause_taxonomy_insert()`)
	held, err := f.db.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if _, err = held.Exec(f.ctx, `SELECT pg_advisory_lock(19274631)`); err != nil {
		t.Fatal(err)
	}
	released := false
	defer func() {
		if !released {
			_, _ = held.Exec(context.Background(), `SELECT pg_advisory_unlock(19274631)`)
		}
	}()
	type response struct {
		status int
		page   discovery.TaxonomySearchPage
		body   string
	}
	done := make(chan response, 1)
	go func() {
		status, page, body := f.post(t, `{"emotion":"joy","page_size":1}`, "taxonomy-owner-session")
		done <- response{status, page, body}
	}()
	deadline := time.Now().Add(8 * time.Second)
	for {
		var waiting bool
		err = f.db.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE application_name=$1 AND wait_event='advisory')`, f.schema).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("creation never reached post-snapshot pre-commit pause")
		}
		time.Sleep(20 * time.Millisecond)
	}
	mustExec(t, f, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, f.docs[0], f.owner)
	if _, err = held.Exec(f.ctx, `SELECT pg_advisory_unlock(19274631)`); err != nil {
		t.Fatal(err)
	}
	released = true
	var first response
	select {
	case first = <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("HTTP creation remained blocked after trigger release")
	}
	if first.status != http.StatusOK || len(first.page.Leads) != 1 || first.page.Leads[0].DocumentID != f.docs[0] || first.page.NextCursor == nil || first.page.Leads[0].Pages[0] != 4 {
		t.Fatal("in-flight snapshot was unexpectedly rewritten or leaked partial response", first.status, first.body)
	}
	// Opening its link rechecks current access independently: it must fail now.
	if f.viewer(t, first.page.Leads[0].SourceURL, "taxonomy-owner-session") == http.StatusOK {
		t.Fatal("revoked document viewer opened from old lead")
	}
	status, page, body := f.post(t, `{"cursor":"`+*first.page.NextCursor+`"}`, "taxonomy-owner-session")
	if status != http.StatusConflict || !strings.Contains(body, "taxonomy_restart") || len(page.Leads) != 0 || f.windowCount(t) != 0 {
		t.Fatal("next request ignored committed revocation", status, body)
	}
}
