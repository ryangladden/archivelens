package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

// A historical succeeded run on the current segmentation must not multiply
// display rows, lend support, or bypass checks on a later saved ordinal.
func TestTaxonomySearchHistoricalRunStillChecksCurrentEvidence(t *testing.T) {
	f := realTaxonomyHTTPDB(t)
	first := f.addDoc(t, 0, "Current passage", "joy", "family_life", 2)
	second := f.addDoc(t, 1, "Later passage", "joy", "family_life", 3)
	old := uuid.New()
	mustExec(t, f, `INSERT INTO classification_runs (id,document_id,segmentation_run_id,status,updated_at,expected_segment_count,emotion_taxonomy_version,theme_taxonomy_version,configuration_version)
	 SELECT $1,$2,segmentation_run_id,'succeeded',updated_at-interval '1 day',1,'emotions-v2','themes-v2','config-v1' FROM classification_runs WHERE document_id=$2`, old, first)
	mustExec(t, f, `INSERT INTO segment_classifications SELECT gen_random_uuid(),$1,$2,content_sha256,'["sadness"]'::jsonb,'','[]'::jsonb FROM segment_classifications WHERE segment_id=$2 AND classification_run_id<>$1`, old, f.segments[0])
	search := func() discovery.TaxonomySearchPage {
		t.Helper()
		status, page, _ := f.post(t, `{"emotion":"joy","page_size":1}`, "taxonomy-owner-session")
		if status != http.StatusOK || len(page.Leads) != 1 || page.NextCursor == nil || page.Leads[0].DocumentID != first ||
			len(page.Leads[0].Support) != 1 || page.Leads[0].Support[0].Label != "joy" || len(page.Leads[0].Pages) != 1 || page.Leads[0].Pages[0] != 2 {
			t.Fatal("historical run changed fresh current-run lead", status)
		}
		return page
	}
	continueWith := func(page discovery.TaxonomySearchPage) {
		t.Helper()
		status, stale, body := f.post(t, `{"cursor":"`+*page.NextCursor+`"}`, "taxonomy-owner-session")
		if status != http.StatusConflict || !strings.Contains(body, "taxonomy_restart") || len(stale.Leads) != 0 || f.windowCount(t) != 0 {
			t.Fatal("changed later current evidence survived continuation", status)
		}
	}
	page := search()
	mustExec(t, f, `UPDATE segment_classifications SET base_emotions='[]' WHERE segment_id=$1 AND classification_run_id=(SELECT id FROM classification_runs WHERE document_id=$2 ORDER BY updated_at DESC,id DESC LIMIT 1)`, f.segments[1], second)
	continueWith(page)
	mustExec(t, f, `UPDATE segment_classifications SET base_emotions='["joy"]' WHERE segment_id=$1`, f.segments[1])
	page = search()
	mustExec(t, f, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, second, f.owner)
	continueWith(page)
}

// Unlike the handler's fast unit tests, this uses the actual auth/session
// SQL, router, five ordered migrations, rank/window SQL and response writer.
func TestTaxonomySearchRealHTTPPostgres(t *testing.T) {
	f := realTaxonomyHTTPDB(t)
	for index := 0; index < 3; index++ {
		f.addDoc(t, index, fmt.Sprintf("Checked passage %d", index), "joy", "family_life", index+2)
	}
	// A competing segment in the first complete run has a DIFFERENT label.
	// Its label must never be borrowed for the selected joy excerpt.
	competitor := uuid.MustParse("ffffffff-ffff-4fff-8fff-ffffffffffff")
	mustExec(t, f, `INSERT INTO document_segments SELECT $1,segmentation_run_id,'Competing passage',first_span_id,last_span_id FROM document_segments WHERE id=$2`, competitor, f.segments[0])
	mustExec(t, f, `INSERT INTO segment_classifications SELECT gen_random_uuid(),c.id,$1,encode(sha256(convert_to('Competing passage','UTF8')),'hex'),'[]'::jsonb,'','["friendship"]'::jsonb FROM classification_runs c WHERE c.document_id=$2`, competitor, f.docs[0])
	mustExec(t, f, `UPDATE segmentation_runs SET expected_segment_count=2 WHERE document_id=$1`, f.docs[0])
	mustExec(t, f, `UPDATE classification_runs SET expected_segment_count=2 WHERE document_id=$1`, f.docs[0])
	for _, malformed := range []string{`{"emotion":"joy","person":"private"}`, `{"emotion":"joy","emotion":"fear"}`, `{"cursor":null}`} {
		if status, _, _ := f.post(t, malformed, "taxonomy-owner-session"); status != 400 {
			t.Fatal("real route accepted unsupported request shape", status)
		}
	}
	if f.windowCount(t) != 0 {
		t.Fatal("malformed input reached window store")
	}
	if status, _, _ := f.post(t, `{"emotion":"joy"}`, ""); status != 401 {
		t.Fatal("anonymous request reached real store", status)
	}
	mustExec(t, f, `UPDATE users SET password_reset_required=true WHERE id=$1`, f.owner)
	if status, _, _ := f.post(t, `{"emotion":"joy"}`, "taxonomy-owner-session"); status != 403 {
		t.Fatal("password reset bypassed", status)
	}
	mustExec(t, f, `UPDATE users SET password_reset_required=false WHERE id=$1`, f.owner)
	search := func(label string, size int) (int, discovery.TaxonomySearchPage, string) {
		return f.post(t, fmt.Sprintf(`{"emotion":%q,"page_size":%d}`, label, size), "taxonomy-owner-session")
	}
	cursor := func(ticket string, token string) (int, discovery.TaxonomySearchPage, string) {
		raw, _ := json.Marshal(struct {
			Cursor string `json:"cursor"`
		}{ticket})
		return f.post(t, string(raw), token)
	}
	status, first, body := search("joy", 1)
	if status != 200 || len(first.Leads) != 1 || first.NextCursor == nil || first.Leads[0].DocumentID != f.docs[0] ||
		first.Leads[0].Snippet != "Checked passage 0" || len(first.Leads[0].Pages) != 1 || first.Leads[0].Pages[0] != 2 ||
		len(first.Leads[0].Support) != 1 || first.Leads[0].Support[0].Label != "joy" || first.Leads[0].Support[0].Tier != "exact" ||
		first.Leads[0].SourceURL != "/documents/"+f.docs[0].String()+"#page=2" || f.viewer(t, first.Leads[0].SourceURL, "taxonomy-owner-session") != http.StatusOK {
		t.Fatal("first HTTP lead was not authorized, checked, or source-linked", status, body)
	}
	if f.viewer(t, first.Leads[0].SourceURL, "taxonomy-foreign-session") == http.StatusOK {
		t.Fatal("foreign user opened source")
	}
	status, both, bothBody := f.post(t, `{"theme":"family_life","emotion":"joy","page_size":1}`, "taxonomy-owner-session")
	if status != 200 || len(both.Leads) != 1 || len(both.Leads[0].Support) != 2 || both.Leads[0].DocumentID != f.docs[0] || both.Leads[0].Snippet != "Checked passage 0" {
		t.Fatal("OR labels were not checked on the same winning passage", status, bothBody)
	}
	status, competitorPage, competitorBody := f.post(t, `{"theme":"friendship","page_size":1}`, "taxonomy-owner-session")
	if status != 200 || len(competitorPage.Leads) != 1 || competitorPage.Leads[0].DocumentID != f.docs[0] || competitorPage.Leads[0].Snippet != "Competing passage" || len(competitorPage.Leads[0].Support) != 1 || competitorPage.Leads[0].Support[0].Label != "friendship" || competitorPage.Leads[0].Pages[0] != 2 {
		t.Fatal("changed requested label borrowed another segment's excerpt", status, competitorBody)
	}
	status, second, body := cursor(*first.NextCursor, "taxonomy-owner-session")
	if status != 200 || len(second.Leads) != 1 || second.NextCursor == nil || second.Leads[0].DocumentID != f.docs[1] || second.Leads[0].Snippet != "Checked passage 1" || second.Leads[0].Pages[0] != 3 {
		t.Fatal("second ordinal was not checked", status, body)
	}
	againStatus, again, _ := cursor(*first.NextCursor, "taxonomy-owner-session")
	if againStatus != 200 || again.NextCursor == nil || *again.NextCursor != *second.NextCursor || again.Leads[0].DocumentID != f.docs[1] {
		t.Fatal("repeat ticket shifted order")
	}
	status, third, _ := cursor(*second.NextCursor, "taxonomy-owner-session")
	if status != 200 || len(third.Leads) != 1 || third.Leads[0].DocumentID != f.docs[2] || third.NextCursor != nil {
		t.Fatal("third ordinal changed or duplicated")
	}
	status, empty, body := search("fear", 1)
	if status != 200 || len(empty.Leads) != 0 || empty.NextCursor != nil {
		t.Fatal("complete empty search became refusal or cursor", status, body)
	}
	if status, _, body := search("not_a_deployed_label", 1); status != 422 {
		t.Fatal("unsupported label became empty")
	} else {
		assertTaxonomyErrorEnvelope(t, body, "unsupported_taxonomy")
	}
	count := f.windowCount(t)
	foreignStatus, _, foreignBody := cursor(*first.NextCursor, "taxonomy-foreign-session")
	forgedStatus, _, forgedBody := cursor(strings.Repeat("A", 43), "taxonomy-foreign-session")
	var foreignError, forgedError struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	assertTaxonomyErrorEnvelope(t, foreignBody, "taxonomy_cursor_unavailable")
	assertTaxonomyErrorEnvelope(t, forgedBody, "taxonomy_cursor_unavailable")
	if json.Unmarshal([]byte(foreignBody), &foreignError) != nil || json.Unmarshal([]byte(forgedBody), &forgedError) != nil ||
		foreignStatus != 410 || forgedStatus != 410 || f.windowCount(t) != count ||
		foreignError.Error.Code != "taxonomy_cursor_unavailable" || foreignError.Error != forgedError.Error || strings.Contains(foreignBody, "Checked passage") {
		t.Fatal("foreign ticket exposed existence or evidence", foreignStatus, forgedStatus)
	}
	// Each of these changes affects a different saved ordinal, including a
	// document NOT on the requested page. Changed windows must be durably gone.
	for _, change := range []struct {
		name           string
		apply, restore func()
	}{
		{"earlier permission", func() {
			mustExec(t, f, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, f.docs[0], f.owner)
		}, func() { mustExec(t, f, `INSERT INTO document_permissions VALUES ($1,$2,'view')`, f.docs[0], f.owner) }},
		{"later permission", func() {
			mustExec(t, f, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, f.docs[2], f.owner)
		}, func() { mustExec(t, f, `INSERT INTO document_permissions VALUES ($1,$2,'view')`, f.docs[2], f.owner) }},
		{"winning label", func() {
			mustExec(t, f, `UPDATE segment_classifications SET base_emotions='[]' WHERE segment_id=$1`, f.segments[2])
		}, func() {
			mustExec(t, f, `UPDATE segment_classifications SET base_emotions='["joy"]' WHERE segment_id=$1`, f.segments[2])
		}},
		{"citation", func() { mustExec(t, f, `UPDATE pages SET page_number=8 WHERE id=$1`, f.pages[0]) }, func() { mustExec(t, f, `UPDATE pages SET page_number=2 WHERE id=$1`, f.pages[0]) }},
	} {
		t.Run(change.name, func(t *testing.T) {
			status, page, body := search("joy", 1)
			if status != 200 || page.NextCursor == nil {
				t.Fatal("fixture search failed", status, body)
			}
			previous := f.windowCount(t)
			change.apply()
			status, stale, body := cursor(*page.NextCursor, "taxonomy-owner-session")
			if status != 409 || !strings.Contains(body, "taxonomy_restart") || strings.Contains(body, "Checked passage") || len(stale.Leads) != 0 || f.windowCount(t) != previous-1 {
				t.Fatal("changed evidence leaked or window survived", status, body)
			}
			assertTaxonomyErrorEnvelope(t, body, "taxonomy_restart")
			change.restore()
			status, _, _ = cursor(*page.NextCursor, "taxonomy-owner-session")
			if status != 410 {
				t.Fatal("restoring evidence resurrected invalidated cursor", status)
			}
		})
	}
	// Both failure modes must return no response lead AND no false durable
	// restart: a failed delete statement, and a deferred failure at COMMIT.
	for _, deferred := range []bool{false, true} {
		status, page, _ := search("joy", 1)
		if status != 200 || page.NextCursor == nil {
			t.Fatal("invalidation fixture failed")
		}
		previous := f.windowCount(t)
		mustExec(t, f, `CREATE FUNCTION refuse_taxonomy_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected delete failure'; END $$`)
		if deferred {
			mustExec(t, f, `CREATE CONSTRAINT TRIGGER refuse_taxonomy_delete AFTER DELETE ON discovery_result_windows DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_taxonomy_delete()`)
		} else {
			mustExec(t, f, `CREATE TRIGGER refuse_taxonomy_delete BEFORE DELETE ON discovery_result_windows FOR EACH ROW EXECUTE FUNCTION refuse_taxonomy_delete()`)
		}
		mustExec(t, f, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, f.docs[0], f.owner)
		status, none, body := cursor(*page.NextCursor, "taxonomy-owner-session")
		if status != 503 || strings.Contains(body, "taxonomy_restart") || strings.Contains(body, "Checked passage") || len(none.Leads) != 0 || f.windowCount(t) != previous {
			t.Fatal("failed delete/commit claimed durable restart or returned evidence", deferred, status, body)
		}
		assertTaxonomyErrorEnvelope(t, body, "taxonomy_evidence_unavailable")
		mustExec(t, f, `DROP TRIGGER refuse_taxonomy_delete ON discovery_result_windows`)
		mustExec(t, f, `DROP FUNCTION refuse_taxonomy_delete()`)
		mustExec(t, f, `INSERT INTO document_permissions VALUES ($1,$2,'view')`, f.docs[0], f.owner)
	}
	// An INSERT constraint deferred to COMMIT must never leak an already
	// projected first page or evict an older window.
	beforeCommitFailure := f.windowCount(t)
	mustExec(t, f, `CREATE FUNCTION refuse_taxonomy_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected commit failure'; END $$`)
	mustExec(t, f, `CREATE CONSTRAINT TRIGGER refuse_taxonomy_insert AFTER INSERT ON discovery_result_windows DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_taxonomy_insert()`)
	status, none, body := search("joy", 1)
	if status != 503 || len(none.Leads) != 0 || strings.Contains(body, "taxonomy_restart") || strings.Contains(body, "Checked passage") || f.windowCount(t) != beforeCommitFailure {
		t.Fatal("failed creation commit wrote response or window", status, body)
	}
	assertTaxonomyErrorEnvelope(t, body, "taxonomy_evidence_unavailable")
	mustExec(t, f, `DROP TRIGGER refuse_taxonomy_insert ON discovery_result_windows`)
	mustExec(t, f, `DROP FUNCTION refuse_taxonomy_insert()`)
	// A truly complete 513-segment run exceeds the private work budget.
	capped := f.addDoc(t, 3, "Cap source", "joy", "family_life", 9)
	mustExec(t, f, `INSERT INTO document_segments SELECT gen_random_uuid(),segmentation_run_id,'Extra passage',first_span_id,last_span_id FROM document_segments CROSS JOIN generate_series(1,512) WHERE id=$1`, f.segments[3])
	mustExec(t, f, `INSERT INTO segment_classifications SELECT gen_random_uuid(),c.id,seg.id,encode(sha256(convert_to('Extra passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb FROM document_segments seg JOIN segmentation_runs s ON s.id=seg.segmentation_run_id JOIN classification_runs c ON c.segmentation_run_id=s.id WHERE c.document_id=$1 AND seg.id<>$2`, capped, f.segments[3])
	mustExec(t, f, `UPDATE segmentation_runs SET expected_segment_count=513 WHERE document_id=$1`, capped)
	mustExec(t, f, `UPDATE classification_runs SET expected_segment_count=513 WHERE document_id=$1`, capped)
	status, none, body = search("joy", 1)
	if status != 409 || !strings.Contains(body, "taxonomy_work_limit") || len(none.Leads) != 0 {
		t.Fatal("513th segment became empty or partial result", status, body)
	}
	assertTaxonomyErrorEnvelope(t, body, "taxonomy_work_limit")
	// Reset the synthetic budget offender before probing an actual SQL outage.
	mustExec(t, f, `DELETE FROM segment_classifications WHERE segment_id IN (SELECT id FROM document_segments WHERE id<>$1 AND segmentation_run_id=(SELECT segmentation_run_id FROM document_segments WHERE id=$1))`, f.segments[3])
	mustExec(t, f, `DELETE FROM document_segments WHERE id<>$1 AND segmentation_run_id=(SELECT segmentation_run_id FROM document_segments WHERE id=$1)`, f.segments[3])
	mustExec(t, f, `UPDATE segmentation_runs SET expected_segment_count=1 WHERE document_id=$1`, capped)
	mustExec(t, f, `UPDATE classification_runs SET expected_segment_count=1 WHERE document_id=$1`, capped)
	status, linked, body := f.post(t, `{"theme":"family_life","page_size":10}`, "taxonomy-owner-session")
	if status != 200 || len(linked.Leads) != 4 {
		t.Fatal("link fixture failed", status, body)
	}
	// No guessed #page when the current winning segment has no page_spans.
	mustExec(t, f, `DELETE FROM page_spans WHERE page_id=$1`, f.pages[3])
	status, linked, body = f.post(t, `{"theme":"family_life","page_size":10}`, "taxonomy-owner-session")
	if status != 200 || len(linked.Leads) != 4 {
		t.Fatal("unlinked-page search unavailable", status, body)
	}
	for _, lead := range linked.Leads {
		if lead.DocumentID == capped {
			if lead.SourceURL != "/documents/"+capped.String() || len(lead.Pages) != 0 || f.viewer(t, lead.SourceURL, "taxonomy-owner-session") != 200 {
				t.Fatal("invented page or broken document fallback", lead)
			}
		}
	}
	mustExec(t, f, `DROP TABLE page_spans`)
	status, none, body = search("joy", 1)
	if status != 503 || !strings.Contains(body, "taxonomy_evidence_unavailable") || len(none.Leads) != 0 {
		t.Fatal("SQL dependency failure masqueraded as empty", status, body)
	}
	assertTaxonomyErrorEnvelope(t, body, "taxonomy_evidence_unavailable")
}
func assertTaxonomyErrorEnvelope(t *testing.T, body, code string) {
	t.Helper()
	var response struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil || response.Error.Code != code || response.Error.Message == "" || uuid.Validate(response.Error.RequestID) != nil || strings.Contains(body, `"leads"`) {
		t.Fatal("unsafe/missing taxonomy error envelope", code, err, body)
	}
}
func mustExec(t *testing.T, f *realTaxonomyHTTPFixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(f.ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}
