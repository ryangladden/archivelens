package discovery

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Two database sessions validate the same snapshot boundary as a future
// result page: a committed revocation after the read snapshot cannot retract
// that in-flight read, but a fresh transaction must observe it.
func TestPostgresStructuredPassageTransactionSnapshotsRevocationAndCitationChanges(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,upload_state text,medium text)`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,emotion_taxonomy_version text,theme_taxonomy_version text)`,
		`CREATE TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text,first_span_id uuid,last_span_id uuid)`,
		`CREATE TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal integer,reading_order numeric GENERATED ALWAYS AS (ordinal) STORED)`,
		`CREATE TABLE pages (id uuid PRIMARY KEY,document_id uuid,page_number integer)`,
		`CREATE TABLE page_spans (page_id uuid,span_id uuid)`,
		`CREATE TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, doc, trans, norm, segRun, run, seg, first, last, page := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	content := "private current passage " + strings.Repeat("x", MaxStructuredSnippetRunes) + "old tail"
	for _, record := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users VALUES ($1)`, []any{user}},
		{`INSERT INTO documents VALUES ($1,'uploaded','visual')`, []any{doc}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{doc, user}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{trans, doc}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{norm, doc, trans}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{segRun, doc, norm}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2026-01-01','emotions-v2','themes-v2')`, []any{run, doc, segRun}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first, last, trans}},
		{`INSERT INTO document_segments VALUES ($1,$2,$3,$4,$5)`, []any{seg, segRun, content, first, last}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,encode(sha256(convert_to($3,'UTF8')),'hex'))`, []any{run, seg, content}},
		{`INSERT INTO pages VALUES ($1,$2,4)`, []any{page, doc}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{page, first}},
	} {
		if _, err := db.Exec(ctx, record.sql, record.args...); err != nil {
			t.Fatal(err)
		}
	}
	refs := []ClassifiedSegment{{DocumentID: doc, SegmentID: seg, SegmentationRunID: segRun, ClassificationRunID: run, FirstSpanID: first, LastSpanID: last}}
	original, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, refs)
	if err != nil || len(original) != 1 || original[0].Snippet != boundedStructuredSnippet(content) || !reflect.DeepEqual(original[0].Pages, []int{4}) {
		t.Fatal("initial permitted excerpt/citation not checked", original, err)
	}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	before, err := RecheckStructuredPassageTextsTx(ctx, tx, user, refs, original)
	if err != nil || !reflect.DeepEqual(before, original) {
		t.Fatal("prior read snapshot was inconsistent", before, err)
	}
	saved := automaticWindowItemRef{documentID: doc, bestSegmentID: seg, excerptStatus: "checked_classification",
		classifiedSource: classifiedSourceReference{classificationRunID: run, segmentationRunID: segRun, firstSpanID: first, lastSpanID: last}}
	if selected, err := RecheckSelectedClassifiedExcerptTx(ctx, tx, user, saved, refs[0], original[0]); err != nil || !reflect.DeepEqual(selected, original[0]) {
		t.Fatal("saved segment ID did not bind current classified excerpt", selected, err)
	}
	if current, err := LoadSavedClassifiedExcerptTx(ctx, tx, user, saved); err != nil || !reflect.DeepEqual(current, original[0]) {
		t.Fatal("saved run/span source did not reconstruct a current permitted segment", current, err)
	}
	key := bytes.Repeat([]byte{7}, 32)
	windowID := uuid.New()
	witness, err := excerptWitness(original[0])
	if err != nil {
		t.Fatal(err)
	}
	saved.classifiedFingerprint, err = keyedClassifiedExcerptFingerprint(key, user, windowID, 0, saved, witness)
	if err != nil {
		t.Fatal(err)
	}
	if current, err := RecheckSavedClassifiedExcerptWitnessTx(ctx, tx, user, windowID, 0, key, saved); err != nil || !reflect.DeepEqual(current, original[0]) {
		t.Fatal("keyed full-text/citation witness did not bind permitted source", current, err)
	}
	wrongKey := bytes.Repeat([]byte{8}, 32)
	if leaked, err := RecheckSavedClassifiedExcerptWitnessTx(ctx, tx, user, windowID, 0, wrongKey, saved); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("rotated key reopened a saved excerpt", leaked, err)
	}
	invalidSource := saved
	invalidSource.classifiedSource.classificationRunID = uuid.New()
	if leaked, err := LoadSavedClassifiedExcerptTx(ctx, tx, user, invalidSource); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("fabricated complete run IDs resolved a different segment", leaked, err)
	}
	forgedRun := refs[0]
	forgedRun.ClassificationRunID = uuid.New()
	if leaked, err := RecheckSelectedClassifiedExcerptTx(ctx, tx, user, saved, forgedRun, original[0]); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("old selected rank borrowed a different classification run", leaked, err)
	}
	for _, forged := range []automaticWindowItemRef{
		{documentID: doc, bestSegmentID: uuid.New(), excerptStatus: "checked_classification", classifiedSource: saved.classifiedSource},
		{documentID: uuid.New(), bestSegmentID: seg, excerptStatus: "checked_classification", classifiedSource: saved.classifiedSource},
		{documentID: doc, bestSegmentID: seg, excerptStatus: "checked_ann", classifiedSource: saved.classifiedSource},
		{documentID: doc, bestSegmentID: seg, excerptStatus: "checked_classification"},
	} {
		if leaked, err := RecheckSelectedClassifiedExcerptTx(ctx, tx, user, forged, refs[0], original[0]); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" || len(leaked.Pages) != 0 {
			t.Fatal("forged saved segment bound another document or evidence lane", leaked, err)
		}
	}
	if _, err = db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, doc, user); err != nil {
		t.Fatal(err)
	}
	inFlight, err := RecheckStructuredPassageTextsTx(ctx, tx, user, refs, original)
	if err != nil || !reflect.DeepEqual(inFlight, original) {
		t.Fatal("in-flight snapshot changed after committed revocation", inFlight, err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if leaked, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("next read did not observe document permission loss", leaked, err)
	}
	fresh, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	if leaked, err := RecheckSavedClassifiedExcerptWitnessTx(ctx, fresh, user, windowID, 0, key, saved); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("saved witness bypassed revoked document permission", leaked, err)
	}
	if err := fresh.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, doc, user); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE pages SET page_number=7 WHERE id=$1`, page); err != nil {
		t.Fatal(err)
	}
	if leaked, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("changed citation page survived fresh snapshot", leaked, err)
	}
	checkWitness := func() (StructuredPassageText, error) {
		t.Helper()
		current, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer current.Rollback(ctx)
		text, err := RecheckSavedClassifiedExcerptWitnessTx(ctx, current, user, windowID, 0, key, saved)
		if err == nil {
			err = current.Commit(ctx)
		}
		return text, err
	}
	if leaked, err := checkWitness(); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("changed citation survived keyed saved witness", leaked, err)
	}
	if _, err = db.Exec(ctx, `UPDATE pages SET page_number=4 WHERE id=$1`, page); err != nil {
		t.Fatal(err)
	}
	// Updating only the non-displayed tail within the SAME run and updating
	// its classification hash used to pass the old snippet-only comparison.
	// A full-content in-process witness must reject it.
	changedContent := strings.TrimSuffix(content, "old tail") + "new tail"
	if boundedStructuredSnippet(changedContent) != original[0].Snippet {
		t.Fatal("tail mutation unexpectedly changed the displayed snippet")
	}
	changeContent := func(value string) {
		t.Helper()
		write, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer write.Rollback(ctx)
		if _, err := write.Exec(ctx, `UPDATE document_segments SET content=$2 WHERE id=$1`, seg, value); err != nil {
			t.Fatal(err)
		}
		if _, err := write.Exec(ctx, `UPDATE segment_classifications SET content_sha256=encode(sha256(convert_to($2,'UTF8')),'hex') WHERE classification_run_id=$1`, run, value); err != nil {
			t.Fatal(err)
		}
		if err := write.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	changeContent(changedContent)
	if current, err := (PostgresStructuredPassageText{DB: db}).LoadStructuredPassageTexts(ctx, user, refs); err != nil || len(current) != 1 || current[0].Snippet != original[0].Snippet || !reflect.DeepEqual(current[0].Pages, original[0].Pages) {
		t.Fatal("tail mutation did not preserve the visible excerpt and pages", current, err)
	}
	if leaked, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("changed segment tail survived full-content recheck", leaked, err)
	}
	if leaked, err := checkWitness(); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("changed hidden content survived keyed saved witness", leaked, err)
	}
	changeContent(content)
	if current, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); err != nil || !reflect.DeepEqual(current, original) {
		t.Fatal("restored content did not pass the same source recheck", current, err)
	}
	if current, err := checkWitness(); err != nil || !reflect.DeepEqual(current, original[0]) {
		t.Fatal("restored content did not pass the keyed saved witness", current, err)
	}
	newRun := uuid.New()
	if _, err = db.Exec(ctx, `INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded','2027-01-01','emotions-v2','themes-v2')`, newRun, doc, segRun); err != nil {
		t.Fatal(err)
	}
	if leaked, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("replaced classification survived fresh snapshot", leaked, err)
	}
	if leaked, err := checkWitness(); !errors.Is(err, ErrStructuredEvidenceChanged) || leaked.Snippet != "" {
		t.Fatal("replaced run survived keyed saved witness", leaked, err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM classification_runs WHERE id=$1`, newRun); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE document_segments SET content='changed passage' WHERE id=$1`, seg); err != nil {
		t.Fatal(err)
	}
	if leaked, err := loadCheckedPassageSnapshot(ctx, db, user, refs, original); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked) != 0 {
		t.Fatal("changed segment content survived fresh snapshot", leaked, err)
	}
}

func loadCheckedPassageSnapshot(ctx context.Context, db interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}, user uuid.UUID, refs []ClassifiedSegment, earlier []StructuredPassageText) ([]StructuredPassageText, error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	current, err := RecheckStructuredPassageTextsTx(ctx, tx, user, refs, earlier)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return current, nil
}
