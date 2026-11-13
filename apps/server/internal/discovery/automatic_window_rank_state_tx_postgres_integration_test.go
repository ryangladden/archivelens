package discovery

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestCompleteRankStateReadsPermittedWholeRunAndDetectsCompetitorEdits(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,upload_state text,medium text,updated_at timestamptz,document_date date,document_date_precision text)`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text,configuration_version text)`,
		`CREATE TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text)`,
		`CREATE TABLE segment_classifications (id uuid PRIMARY KEY,classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	owner, other, doc, trans, norm, segmentation, run := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	selected := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	competitor := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'uploaded','visual',$2)`, []any{doc, stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{doc, owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans, doc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm, doc, trans, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,2)`, []any{segmentation, doc, norm, stamp}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,2,'emotions-v2','themes-v2','config-v1')`, []any{run, doc, segmentation, stamp}},
		{`INSERT INTO document_segments VALUES ($1,$3,'selected passage'),($2,$3,'competing passage')`, []any{selected, competitor, segmentation}},
		{`INSERT INTO segment_classifications VALUES
 ($1,$3,$4,encode(sha256(convert_to('selected passage','UTF8')),'hex'),'["joy"]','','["family_life"]'),
 ($2,$3,$5,encode(sha256(convert_to('competing passage','UTF8')),'hex'),'["joy"]','','["education_learning"]')`, []any{uuid.New(), uuid.New(), run, selected, competitor}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	source := ClassifiedSegment{DocumentID: doc, SegmentID: selected, SegmentationRunID: segmentation, ClassificationRunID: run}
	key, plan := bytes.Repeat([]byte{7}, 32), [32]byte{1}
	capture := func(user uuid.UUID, budget int, isolation pgx.TxIsoLevel) (classifiedRankState, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: isolation, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		state, err := loadCurrentCompleteRankStateTx(ctx, tx, user, source, budget)
		if err == nil {
			err = tx.Commit(ctx)
		}
		return state, err
	}
	original, err := capture(owner, maxClassifiedWindowRankRows, pgx.RepeatableRead)
	if err != nil || len(original.Rows) != 2 {
		t.Fatal("complete permitted run was refused", err)
	}
	requestedEmotions := []AutomaticTaxonomyCriterion{{Label: "joy", Match: "exact"}}
	requestedThemes := []AutomaticTaxonomyCriterion{{Label: "family_life", Match: "exact"}, {Label: "education_learning", Match: "adjacent"}}
	if err := checkCompleteTaxonomyWinner(original, selected, requestedEmotions, requestedThemes); err != nil {
		t.Fatal("selected source did not win original complete run", err)
	}
	captureChecked := func(budget int) ([][32]byte, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		fingerprints, err := capturePrivateRankWitnessesTx(ctx, tx, owner, key, plan,
			[]ClassifiedSegment{source}, requestedEmotions, requestedThemes, budget)
		if err == nil {
			err = tx.Commit(ctx)
		}
		return fingerprints, err
	}
	originalFingerprints, err := captureChecked(2)
	if err != nil || len(originalFingerprints) != 1 {
		t.Fatal("whole-run witness refused original winner", err)
	}
	oldDigest, err := keyedCompleteRankFingerprint(key, owner, plan, original)
	if err != nil || originalFingerprints[0] != oldDigest {
		t.Fatal("checked capture and canonical whole-run witness disagree", err)
	}
	if _, err := capture(other, 2, pgx.RepeatableRead); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("foreign access read whole run", err)
	}
	if _, err := capture(owner, 1, pgx.RepeatableRead); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("partial budget sampled run", err)
	}
	if _, err := capture(owner, 2, pgx.ReadCommitted); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("read-committed captured split snapshot", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["family_life"]' WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	current, err := capture(owner, 2, pgx.RepeatableRead)
	if err != nil || len(current.Rows) != 2 {
		t.Fatal("same-run competitor edit damaged completeness", err)
	}
	if err := checkCompleteTaxonomyWinner(current, selected, requestedEmotions, requestedThemes); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("new stronger competitor did not invalidate selected passage", err)
	}
	if fingerprints, err := captureChecked(2); !errors.Is(err, ErrStructuredEvidenceChanged) || len(fingerprints) != 0 {
		t.Fatal("changed competitor produced a partial ranked witness order", fingerprints, err)
	}
	currentDigest, err := keyedCompleteRankFingerprint(key, owner, plan, current)
	if err != nil || currentDigest == oldDigest {
		t.Fatal("competitor edit escaped complete-run equality witness", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256=$2 WHERE segment_id=$1`, competitor, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := capture(owner, 2, pgx.RepeatableRead); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale content hash captured as complete", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256=encode(sha256(convert_to('competing passage','UTF8')),'hex') WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM segment_classifications WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := capture(owner, 2, pgx.RepeatableRead); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("partial classification captured as complete", err)
	}
	// A second accessible complete run must consume the remaining shared
	// budget, not receive its own fresh per-document allowance.
	secondDoc, trans2, norm2, seg2, run2, segment2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'uploaded','visual',$2)`, []any{secondDoc, stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{secondDoc, owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans2, secondDoc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm2, secondDoc, trans2, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{seg2, secondDoc, norm2, stamp}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,1,'emotions-v2','themes-v2','config-v1')`, []any{run2, secondDoc, seg2, stamp}},
		{`INSERT INTO document_segments VALUES ($1,$2,'other passage')`, []any{segment2, seg2}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('other passage','UTF8')),'hex'),'["joy"]','','[]')`, []any{uuid.New(), run2, segment2}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	readOrder := func(sources []ClassifiedSegment, budget int) ([]classifiedRankState, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		states, err := loadCompleteRankStatesTx(ctx, tx, owner, sources, budget)
		if err == nil {
			err = tx.Commit(ctx)
		}
		return states, err
	}
	secondSource := ClassifiedSegment{DocumentID: secondDoc, SegmentID: segment2, SegmentationRunID: seg2, ClassificationRunID: run2}
	readCandidates := func(user uuid.UUID, isolation pgx.TxIsoLevel) ([]uuid.UUID, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: isolation, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		ids, err := loadCompleteTaxonomyCandidatesTx(ctx, tx, user,
			ClassificationCandidateQuery{Emotions: []string{"joy"}})
		if err == nil {
			err = tx.Commit(ctx)
		}
		return ids, err
	}
	// Restore the first run's missing row so this tests the shared budget,
	// not the separate incomplete-run refusal above.
	if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('competing passage','UTF8')),'hex'),'["joy"]','','["education_learning"]')`, uuid.New(), run, competitor); err != nil {
		t.Fatal(err)
	}
	if ids, err := readCandidates(owner, pgx.RepeatableRead); err != nil || len(ids) != 2 {
		t.Fatal("complete permission-scoped candidate source lost matches", ids, err)
	}
	if ids, err := readCandidates(other, pgx.RepeatableRead); err != nil || len(ids) != 0 {
		t.Fatal("foreign candidate scope disclosed documents", ids, err)
	}
	if ids, err := readCandidates(owner, pgx.ReadCommitted); !errors.Is(err, ErrInvalidCandidate) || len(ids) != 0 {
		t.Fatal("read-committed candidate source escaped snapshot guard", ids, err)
	}
	rankPlan := AutomaticCriteriaPlan{Query: "letters about joy and family", Emotions: requestedEmotions, Themes: requestedThemes}
	// Plan mappings must retain the user's phrase, not just the deployed label.
	rankPlan.Emotions = []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"}}
	rankPlan.Themes = []AutomaticTaxonomyCriterion{{RequestedTerm: "family", Label: "family_life", Match: "exact"},
		{RequestedTerm: "education", Label: "education_learning", Match: "adjacent"}}
	rank := func(p AutomaticCriteriaPlan) ([]originalTaxonomyRank, error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		ordered, err := rankOriginalTaxonomyOnlyTx(ctx, tx, owner, p, key)
		if err == nil {
			err = tx.Commit(ctx)
		}
		return ordered, err
	}
	originalOrder, err := rank(rankPlan)
	if err != nil || len(originalOrder) != 2 || originalOrder[0].documentID != doc || originalOrder[0].selectedSegmentID != selected ||
		originalOrder[1].documentID != secondDoc || originalOrder[0].fingerprint == ([32]byte{}) {
		t.Fatal("original full-run taxonomy order was not selected in one snapshot", err)
	}
	snapshot, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Rollback(ctx)
	beforeEdit, err := rankOriginalTaxonomyOnlyTx(ctx, snapshot, owner, rankPlan, key)
	if err != nil || len(beforeEdit) != 2 || beforeEdit[0].selectedSegmentID != selected {
		t.Fatal("original read view did not select the checked passage", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["family_life"]' WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	stillOriginal, err := rankOriginalTaxonomyOnlyTx(ctx, snapshot, owner, rankPlan, key)
	if err != nil || len(stillOriginal) != 2 || stillOriginal[0].selectedSegmentID != selected ||
		stillOriginal[0].fingerprint != beforeEdit[0].fingerprint {
		t.Fatal("new label appeared inside original ranking snapshot", err)
	}
	if err := snapshot.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	changedOrder, err := rank(rankPlan)
	if err != nil || len(changedOrder) != 2 || changedOrder[0].selectedSegmentID != competitor ||
		changedOrder[0].fingerprint == originalOrder[0].fingerprint {
		t.Fatal("later competing label edit was mistaken for original ranked evidence", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["education_learning"]' WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	unservedPlan := rankPlan
	unservedPlan.Unserved = []string{"unserved_clause"}
	if got, err := rank(unservedPlan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got) != 0 {
		t.Fatal("unserved request silently dropped its unsupported clause", got, err)
	}
	if states, err := readOrder([]ClassifiedSegment{source, secondSource}, 3); err != nil || len(states) != 2 || len(states[0].Rows)+len(states[1].Rows) != 3 {
		t.Fatal("complete two-document order was refused", err)
	}
	if states, err := readOrder([]ClassifiedSegment{source, secondSource}, 2); !errors.Is(err, ErrStructuredEvidenceChanged) || len(states) != 0 {
		t.Fatal("whole-window cap returned a partial order", states, err)
	}
	if states, err := readOrder([]ClassifiedSegment{source, source}, 3); !errors.Is(err, ErrInvalidCandidate) || len(states) != 0 {
		t.Fatal("duplicate document was accepted as independent rank evidence", states, err)
	}
	forged := source
	forged.SegmentID = uuid.New()
	if states, err := readOrder([]ClassifiedSegment{forged}, 3); !errors.Is(err, ErrStructuredEvidenceChanged) || len(states) != 0 {
		t.Fatal("selected segment absent from complete run was accepted", states, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1`, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := capture(owner, 2, pgx.RepeatableRead); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked document captured current rank", err)
	}
	if ids, err := readCandidates(owner, pgx.RepeatableRead); err != nil || len(ids) != 1 || ids[0] != secondDoc {
		t.Fatal("revoked document remained in bounded candidate source", ids, err)
	}
	// The 201st *authorized*, complete match must refuse the entire private
	// order, not silently truncate it to a convenient first page.
	for _, sql := range []string{
		`CREATE TEMP TABLE extra_rank_candidates AS SELECT gen_random_uuid() AS doc,gen_random_uuid() AS trans,
 gen_random_uuid() AS norm,gen_random_uuid() AS seg_run,gen_random_uuid() AS class_run,
 gen_random_uuid() AS segment,gen_random_uuid() AS class_row FROM generate_series(1,200)`,
		`INSERT INTO documents SELECT doc,'uploaded','visual','2026-01-01'::timestamptz,NULL,NULL FROM extra_rank_candidates`,
		`INSERT INTO transcription_versions SELECT trans,doc,'succeeded','2026-01-01' FROM extra_rank_candidates`,
		`INSERT INTO normalization_versions SELECT norm,doc,trans,'succeeded','2026-01-01' FROM extra_rank_candidates`,
		`INSERT INTO segmentation_runs SELECT seg_run,doc,norm,'succeeded','2026-01-01',1 FROM extra_rank_candidates`,
		`INSERT INTO classification_runs SELECT class_run,doc,seg_run,'succeeded','2026-01-01',1,'emotions-v2','themes-v2','config-v1' FROM extra_rank_candidates`,
		`INSERT INTO document_segments SELECT segment,seg_run,'matched passage' FROM extra_rank_candidates`,
		`INSERT INTO segment_classifications SELECT class_row,class_run,segment,
 encode(sha256(convert_to('matched passage','UTF8')),'hex'),'["joy"]'::jsonb,'','[]'::jsonb FROM extra_rank_candidates`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions SELECT doc,$1 FROM extra_rank_candidates`, owner); err != nil {
		t.Fatal(err)
	}
	if ids, err := readCandidates(owner, pgx.RepeatableRead); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(ids) != 0 {
		t.Fatal("201st authorized match became a truncated complete order", ids, err)
	}
	if got, err := rank(rankPlan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got) != 0 {
		t.Fatal("capped source produced a partial original ranking", got, err)
	}
}
