package discovery

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestPostgresSavedClassifiedExcerptsCheckWholeOrderInOneSnapshot(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,title text,document_type text,document_date date,document_date_precision text,updated_at timestamptz,upload_state text,medium text)`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,emotion_taxonomy_version text,theme_taxonomy_version text,expected_segment_count integer)`,
		`CREATE TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text,first_span_id uuid,last_span_id uuid)`,
		`CREATE TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal integer,reading_order numeric GENERATED ALWAYS AS (ordinal) STORED)`,
		`CREATE TABLE pages (id uuid PRIMARY KEY,document_id uuid,page_number integer)`,
		`CREATE TABLE page_spans (page_id uuid,span_id uuid)`,
		`CREATE TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, classDoc, metaDoc := uuid.New(), uuid.New(), uuid.New()
	trans, norm, segRun, run, seg, first, last, page := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	updated := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, insert := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users VALUES ($1)`, []any{user}},
		{`INSERT INTO documents VALUES ($1,'private classified','letter',NULL,NULL,$3,'uploaded','visual'),($2,'private metadata','letter',NULL,NULL,$3,'uploaded','visual')`, []any{classDoc, metaDoc, updated}},
		{`INSERT INTO document_permissions VALUES ($1,$3),($2,$3)`, []any{classDoc, metaDoc, user}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans, classDoc, updated}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm, classDoc, trans, updated}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{segRun, classDoc, norm, updated}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,'emotions-v2','themes-v2',1)`, []any{run, classDoc, segRun, updated}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first, last, trans}},
		{`INSERT INTO document_segments VALUES ($1,$2,'private full content',$3,$4)`, []any{seg, segRun, first, last}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('private full content','UTF8')),'hex'),'["joy"]','','["family_life"]')`, []any{run, seg}},
		{`INSERT INTO pages VALUES ($1,$2,2)`, []any{page, classDoc}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{page, first}},
	} {
		if _, err := db.Exec(ctx, insert.sql, insert.args...); err != nil {
			t.Fatal(err)
		}
	}
	source := classifiedSourceReference{classificationRunID: run, segmentationRunID: segRun, firstSpanID: first, lastSpanID: last}
	original, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, []ClassifiedSegment{{DocumentID: classDoc, SegmentID: seg,
		ClassificationRunID: run, SegmentationRunID: segRun, FirstSpanID: first, LastSpanID: last}})
	if err != nil || len(original) != 1 {
		t.Fatal(err)
	}
	witness, err := excerptWitness(original[0])
	if err != nil {
		t.Fatal(err)
	}
	refs := automaticWindowReferences{owner: user, scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion,
		structuredStatus: "ok", semanticStatus: "not_requested", taxonomyDependent: true,
		items: []automaticWindowItemRef{
			{documentID: classDoc, documentRevision: updated, metadataDigest: metadataSnapshotDigest(StructuredEvidence{DocumentID: classDoc, Title: "private classified", DocumentType: "letter"}),
				bestSegmentID: seg, excerptStatus: "checked_classification", classifiedSource: source, classifiedWitness: witness},
			{documentID: metaDoc, documentRevision: updated, metadataDigest: metadataSnapshotDigest(StructuredEvidence{DocumentID: metaDoc, Title: "private metadata", DocumentType: "letter"}), excerptStatus: "metadata_only"},
		}}
	plan := privateTestPlan()
	plan.Themes = []AutomaticTaxonomyCriterion{{Label: "test"}}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{9}, 32)}
	ticket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1)
	if err != nil {
		t.Fatal("same-statement creation proof failed", err)
	}
	check := func() ([]StructuredPassageText, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		window, err := store.lookupWindowTx(ctx, tx, user, ticket)
		if err != nil {
			return nil, err
		}
		texts, err := store.checkCurrentClassifiedExcerptsTx(ctx, tx, window)
		if err == nil {
			err = tx.Commit(ctx)
		}
		return texts, err
	}
	if checked, err := check(); err != nil || len(checked) != 1 || !reflect.DeepEqual(checked[0], original[0]) {
		t.Fatal("same snapshot failed to recheck whole classified order", checked, err)
	}
	trustedSource := ClassifiedSegment{DocumentID: classDoc, SegmentID: seg, ClassificationRunID: run, SegmentationRunID: segRun,
		FirstSpanID: first, LastSpanID: last, Emotions: []string{"joy"}, Themes: []string{"family_life"}}
	checkTrustedLabels := func() error {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		err = RecheckTrustedSelectedTaxonomyTx(ctx, tx, user, trustedSource, []string{"joy"}, []string{"family_life"})
		if err == nil {
			err = tx.Commit(ctx)
		}
		return err
	}
	if err := checkTrustedLabels(); err != nil {
		t.Fatal("original selected taxonomy failed current evidence check", err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=2 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("incomplete current run passed selected excerpt check", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("incomplete run created a classified window", newTicket, err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=1 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM segment_classifications WHERE classification_run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("missing classified segment became a complete nonmatch", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("missing classified row created a window", newTicket, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('private full content','UTF8')),'hex'),'["joy"]','','["family_life"]')`, run, seg); err != nil {
		t.Fatal(err)
	}
	// A same-run taxonomy edit is NOT detected by this helper: the future
	// original-label witness must reject it before any cursor can deliver.
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["education_learning"]' WHERE classification_run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if checked, err := check(); err != nil || len(checked) != 1 {
		t.Fatal("test requires a currently complete run despite changed original labels", checked, err)
	}
	if err := checkTrustedLabels(); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("changed selected label survived trusted in-process recheck", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["family_life"]' WHERE classification_run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if err := checkTrustedLabels(); err != nil {
		t.Fatal("restored selected label did not pass trusted in-process recheck", err)
	}
	// Changing a competing segment in the same complete run can change the
	// document's earlier taxonomy ranking without touching the selected source.
	// Neither the saved-window helper nor the selected-only in-process guard
	// witnesses that competitor: a whole-run ORIGINAL ranking witness is needed.
	competitor := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,'competing passage',$3,$4)`, competitor, segRun, first, last); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('competing passage','UTF8')),'hex'),'["joy"]','','["family_life"]')`, run, competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segmentation_runs SET expected_segment_count=2 WHERE id=$1`, segRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=2 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["education_learning"]' WHERE classification_run_id=$1 AND segment_id=$2`, run, competitor); err != nil {
		t.Fatal(err)
	}
	if checked, err := check(); err != nil || len(checked) != 1 {
		t.Fatal("counterexample requires competitor edit to escape saved selected-only witness", checked, err)
	}
	if err := checkTrustedLabels(); err != nil {
		t.Fatal("selected-only guard unexpectedly checked a competing segment", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM segment_classifications WHERE classification_run_id=$1 AND segment_id=$2`, run, competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_segments WHERE id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segmentation_runs SET expected_segment_count=1 WHERE id=$1`, segRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=1 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	// The exact 512-segment boundary remains eligible for the private
	// complete-run check before one more segment makes the same run ineligible.
	if _, err := db.Exec(ctx, `INSERT INTO document_segments
  SELECT gen_random_uuid(),$1,'other segment content',$2,$3 FROM generate_series(1,511)`, segRun, first, last); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO segment_classifications
  SELECT $1,seg.id,encode(sha256(convert_to(seg.content,'UTF8')),'hex'),'["joy"]'::jsonb,'','["family_life"]'::jsonb
  FROM document_segments seg WHERE seg.segmentation_run_id=$2 AND seg.id<>$3`, run, segRun, seg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segmentation_runs SET expected_segment_count=512 WHERE id=$1`, segRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=512 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if checked, err := check(); err != nil || len(checked) != 1 {
		t.Fatal("complete run at the 512-segment boundary was refused", checked, err)
	}
	lastCompetitor := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,'other segment content',$3,$4)`, lastCompetitor, segRun, first, last); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to('other segment content','UTF8')),'hex'),'["joy"]','','["family_life"]')`, run, lastCompetitor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segmentation_runs SET expected_segment_count=513 WHERE id=$1`, segRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=513 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	// Prove this is genuinely complete rather than just rejected as unknown.
	status, err := (PostgresClassifiedEvidence{DB: db}).LoadClassificationStatus(ctx, user,
		ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{classDoc}, Emotions: []string{"joy"}})
	if err != nil || len(status) != 1 || status[0].Status != "matched" {
		t.Fatal("513-segment fixture must be a complete current run", status, err)
	}
	// Even an actually complete 513-segment run is beyond the creation and
	// continuation work bound; neither path may treat it as deliverable.
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("oversized complete run passed saved-window recheck", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("oversized complete run created a private window", newTicket, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM segment_classifications WHERE segment_id<>$1`, seg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_segments WHERE id<>$1`, seg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segmentation_runs SET expected_segment_count=1 WHERE id=$1`, segRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET expected_segment_count=1 WHERE id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, classDoc, user); err != nil {
		t.Fatal(err)
	}
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("earlier classified ordinal bypassed revocation", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("revoked source created a new classified window", newTicket, err)
	}
	var windows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, user).Scan(&windows); err != nil || windows != 1 {
		t.Fatal("failed creation committed insertion/eviction", windows, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, classDoc, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, metaDoc, user); err != nil {
		t.Fatal(err)
	}
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("later metadata ordinal bypassed revocation", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("revoked later ordinal committed a new classified window", newTicket, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, metaDoc, user); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_segments SET content='private changed content' WHERE id=$1`, seg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256=encode(sha256(convert_to('private changed content','UTF8')),'hex') WHERE classification_run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("changed text inside the same run created a window", newTicket, err)
	}
	if _, err := db.Exec(ctx, `UPDATE document_segments SET content='private full content' WHERE id=$1`, seg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256=encode(sha256(convert_to('private full content','UTF8')),'hex') WHERE classification_run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET page_number=3 WHERE id=$1`, page); err != nil {
		t.Fatal(err)
	}
	if leaked, err := check(); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("changed citation survived saved full-order read", leaked, err)
	}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, plan, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || newTicket != "" {
		t.Fatal("changed citation created a new classified window", newTicket, err)
	}
	limited := refs
	limited.candidateLimited = true
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, limited, plan, 1); !errors.Is(err, ErrAutomaticCriteriaUnserved) || newTicket != "" {
		t.Fatal("capped source claimed an evidence-complete classified window", newTicket, err)
	}
	unserved := plan
	unserved.Unserved = []string{"unsupported_clause"}
	if newTicket, err := store.createCheckedClassifiedExcerptWindow(ctx, refs, unserved, 1); !errors.Is(err, ErrAutomaticCriteriaUnserved) || newTicket != "" {
		t.Fatal("unsupported criterion disappeared at classified creation", newTicket, err)
	}
}
