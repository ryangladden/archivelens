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

func TestOriginalTaxonomyDisplaySharesRankingAndPermissionSnapshot(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	for _, sql := range []string{
		`CREATE TABLE documents (id uuid PRIMARY KEY,title text,document_type text,document_date date,document_date_precision text,updated_at timestamptz,upload_state text,medium text)`,
		`CREATE TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text,configuration_version text)`,
		`CREATE TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,content text,first_span_id uuid,last_span_id uuid)`,
		`CREATE TABLE segment_classifications (id uuid PRIMARY KEY,classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
		`CREATE TABLE document_spans (id uuid PRIMARY KEY,transcription_version_id uuid,ordinal integer,reading_order numeric GENERATED ALWAYS AS (ordinal) STORED)`,
		`CREATE TABLE pages (id uuid PRIMARY KEY,document_id uuid,page_number integer)`,
		`CREATE TABLE page_spans (page_id uuid,span_id uuid)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	owner, doc, trans, norm, segRun, run, selected, first, last, page := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users VALUES ($1)`, []any{owner}},
		{`INSERT INTO documents VALUES ($1,'Private letter','letter',NULL,NULL,$2,'uploaded','visual')`, []any{doc, stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{doc, owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans, doc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm, doc, trans, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{segRun, doc, norm, stamp}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,1,'emotions-v2','themes-v2','config-v1')`, []any{run, doc, segRun, stamp}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first, last, trans}},
		{`INSERT INTO document_segments VALUES ($1,$2,'Full original passage',$3,$4)`, []any{selected, segRun, first, last}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('Full original passage','UTF8')),'hex'),'["joy"]','','[]')`, []any{uuid.New(), run, selected}},
		{`INSERT INTO pages VALUES ($1,$2,2)`, []any{page, doc}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{page, first}},
	} {
		if _, err := db.Exec(ctx, row.sql, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	plan := AutomaticCriteriaPlan{Query: "letters about joy", Emotions: []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"}}}
	key := bytes.Repeat([]byte{7}, 32)
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	ranked, err := rankOriginalTaxonomyOnlyTx(ctx, tx, owner, plan, key)
	if err != nil || len(ranked) != 1 || ranked[0].selectedSegmentID != selected {
		t.Fatal("ranked candidate missing", err)
	}
	// This write commits AFTER the ranking snapshot: the in-flight excerpt
	// still uses its original page; a fresh transaction observes the edit.
	if _, err := db.Exec(ctx, `UPDATE pages SET page_number=3 WHERE id=$1`, page); err != nil {
		t.Fatal(err)
	}
	original, err := loadOriginalTaxonomyDisplayTx(ctx, tx, owner, ranked)
	if err != nil || len(original.items) != 1 || len(original.excerpts) != 1 || len(original.excerpts[0].Pages) != 1 || original.excerpts[0].Pages[0] != 2 ||
		original.items[0].rankFingerprint != ranked[0].fingerprint {
		t.Fatal("display evidence escaped original ranking snapshot", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	read := func(user uuid.UUID, selectedOrder []originalTaxonomyRank) (originalTaxonomyDisplay, error) {
		t.Helper()
		current, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer current.Rollback(ctx)
		return loadOriginalTaxonomyDisplayTx(ctx, current, user, selectedOrder)
	}
	changed, err := read(owner, ranked)
	if err != nil || len(changed.excerpts) != 1 || changed.excerpts[0].Pages[0] != 3 ||
		changed.items[0].ref.classifiedWitness.pagesDigest == original.items[0].ref.classifiedWitness.pagesDigest {
		t.Fatal("changed citation was mistaken for original witness", err)
	}
	if leaked, err := read(uuid.New(), ranked); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked.items) != 0 {
		t.Fatal("other user read original display", err)
	}
	// Two ordinals must be checked together. Revoking either one invalidates
	// the entire private read, never a partial first-page handoff.
	otherDoc, trans2, norm2, segRun2, run2, segment2, first2, last2, page2 :=
		uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'Other private letter','letter',NULL,NULL,$2,'uploaded','visual')`, []any{otherDoc, stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{otherDoc, owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans2, otherDoc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm2, otherDoc, trans2, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{segRun2, otherDoc, norm2, stamp}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,1,'emotions-v2','themes-v2','config-v1')`, []any{run2, otherDoc, segRun2, stamp}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first2, last2, trans2}},
		{`INSERT INTO document_segments VALUES ($1,$2,'Other full passage',$3,$4)`, []any{segment2, segRun2, first2, last2}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('Other full passage','UTF8')),'hex'),'["joy"]','','["family_life"]')`, []any{uuid.New(), run2, segment2}},
		{`INSERT INTO pages VALUES ($1,$2,5)`, []any{page2, otherDoc}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{page2, first2}},
	} {
		if _, err := db.Exec(ctx, row.sql, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	competitor := uuid.New()
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO document_segments VALUES ($1,$2,'Competing full passage',$3,$4)`, []any{competitor, segRun2, first2, last2}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('Competing full passage','UTF8')),'hex'),'[]','','[]')`, []any{uuid.New(), run2, competitor}},
		{`UPDATE segmentation_runs SET expected_segment_count=2 WHERE id=$1`, []any{segRun2}},
		{`UPDATE classification_runs SET expected_segment_count=2 WHERE id=$1`, []any{run2}},
	} {
		if _, err := db.Exec(ctx, row.sql, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	secondRead, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer secondRead.Rollback(ctx)
	// Compare the ORIGINAL full-plan path to the sealed-mapping-only path
	// under the same database snapshot. Requested terms are deliberately
	// different while mapped labels and exact/adjacent tiers overlap.
	for _, shape := range []struct {
		name             string
		emotions, themes []AutomaticTaxonomyCriterion
	}{
		{"emotion exact", []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"}}, nil},
		{"emotion adjacent", []AutomaticTaxonomyCriterion{{RequestedTerm: "feeling good", Label: "joy", Match: "adjacent"}}, nil},
		{"same label two distinct terms", []AutomaticTaxonomyCriterion{
			{RequestedTerm: "joy", Label: "joy", Match: "exact"}, {RequestedTerm: "happiness", Label: "joy", Match: "exact"}}, nil},
		{"overlap exact and adjacent", []AutomaticTaxonomyCriterion{
			{RequestedTerm: "joy", Label: "joy", Match: "exact"}, {RequestedTerm: "happiness", Label: "joy", Match: "adjacent"}}, nil},
		{"theme only", nil, []AutomaticTaxonomyCriterion{{RequestedTerm: "family", Label: "family_life", Match: "exact"}}},
		{"emotion theme and repeated theme", []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "adjacent"}},
			[]AutomaticTaxonomyCriterion{{RequestedTerm: "family", Label: "family_life", Match: "exact"}, {RequestedTerm: "kinship", Label: "family_life", Match: "adjacent"}}},
	} {
		requested := plan
		requested.Emotions, requested.Themes = shape.emotions, shape.themes
		full, rankErr := rankOriginalTaxonomyOnlyTx(ctx, secondRead, owner, requested, key)
		if rankErr != nil || len(full) == 0 {
			t.Fatal("original rank rejected supported shape", shape.name, rankErr)
		}
		mapping, mapErr := canonicalTaxonomyCursorMapping(requested)
		if mapErr != nil {
			t.Fatal("mapping rejected supported shape", shape.name, mapErr)
		}
		fingerprint, fpErr := fingerprintAutomaticWindow(owner, requested, nil, key)
		if fpErr != nil {
			t.Fatal(fpErr)
		}
		var original [32]byte
		copy(original[:], fingerprint)
		mapped, mapErr := rankTaxonomyMappingTx(ctx, secondRead, owner, mapping, original, key)
		if mapErr != nil || !reflect.DeepEqual(mapped, full) {
			t.Fatal("mapping rerank diverged from original", shape.name, mapErr)
		}
	}
	duplicateTerm := plan
	duplicateTerm.Emotions = []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"},
		{RequestedTerm: "joy", Label: "joy", Match: "adjacent"}}
	if ranks, rankErr := rankOriginalTaxonomyOnlyTx(ctx, secondRead, owner, duplicateTerm, key); !errors.Is(rankErr, ErrInvalidCandidate) || len(ranks) != 0 {
		t.Fatal("unvalidated overlapping original plan was accepted", rankErr)
	}
	twoRanks, err := rankOriginalTaxonomyOnlyTx(ctx, secondRead, owner, plan, key)
	if err != nil || len(twoRanks) != 2 {
		t.Fatal("two-document rank failed", err)
	}
	twoDisplayed, err := loadOriginalTaxonomyDisplayTx(ctx, secondRead, owner, twoRanks)
	if err != nil || len(twoDisplayed.items) != 2 {
		t.Fatal("two-document display failed", err)
	}
	if err := secondRead.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: key, MappingKey: bytes.Repeat([]byte{11}, 32)}
	for _, invalid := range [][]byte{nil, bytes.Repeat([]byte{2}, 31), key} {
		badStore := store
		badStore.MappingKey = invalid
		if partial, createErr := badStore.createOriginalTaxonomyWindow(ctx, owner, plan, 1); !errors.Is(createErr, ErrInvalidCandidate) || partial.nextTicket != "" || len(partial.first.items) != 0 {
			t.Fatal("missing/invalid/reused mapping key created window", createErr)
		}
	}
	unsupported := plan
	unsupported.Emotions = []AutomaticTaxonomyCriterion{{RequestedTerm: "private", Label: "not_deployed", Match: "exact"}}
	overflow := plan
	overflow.Emotions = make([]AutomaticTaxonomyCriterion, 29)
	for i := range overflow.Emotions {
		overflow.Emotions[i] = AutomaticTaxonomyCriterion{RequestedTerm: "private", Label: "joy", Match: "exact"}
	}
	for _, invalidPlan := range []AutomaticCriteriaPlan{unsupported, overflow} {
		if partial, createErr := store.createOriginalTaxonomyWindow(ctx, owner, invalidPlan, 1); createErr == nil || partial.nextTicket != "" || len(partial.first.items) != 0 {
			t.Fatal("unsupported/overflow mapping created window", createErr)
		}
	}
	var countBefore int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows`).Scan(&countBefore); err != nil || countBefore != 0 {
		t.Fatal("failed sealing left window", countBefore, err)
	}
	empty, searchErr := store.SearchExactTaxonomy(ctx, owner, "parenthood", "", 1)
	if searchErr != nil || len(empty.Leads) != 0 || empty.NextCursor != nil {
		t.Fatal("fully checked empty taxonomy search needs 200-style empty, no cursor", searchErr)
	}
	var emptyWindowCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows`).Scan(&emptyWindowCount); err != nil || emptyWindowCount != 0 {
		t.Fatal("empty search wrote a window", emptyWindowCount, err)
	}
	if leaked, searchErr := store.SearchExactTaxonomy(ctx, owner, "not_deployed", "", 1); !errors.Is(searchErr, ErrTaxonomyUnsupported) || len(leaked.Leads) != 0 {
		t.Fatal("unsupported taxonomy label became empty search", searchErr)
	}
	orFirst, searchErr := store.SearchExactTaxonomy(ctx, owner, "family_life", "joy", 1)
	if searchErr != nil || len(orFirst.Leads) != 1 || orFirst.NextCursor == nil || orFirst.Leads[0].DocumentID != otherDoc ||
		len(orFirst.Leads[0].Support) != 2 || orFirst.Leads[0].Snippet != "Other full passage" {
		t.Fatal("exact OR categories were borrowed across passages or ranked incorrectly", searchErr, orFirst)
	}
	orWindow, lookupErr := store.Lookup(ctx, owner, *orFirst.NextCursor)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1`, orWindow.id); err != nil {
		t.Fatal(err)
	}
	publicFirst, searchErr := store.SearchExactTaxonomy(ctx, owner, "", "joy", 1)
	if searchErr != nil || len(publicFirst.Leads) != 1 || publicFirst.NextCursor == nil ||
		len(publicFirst.Leads[0].Support) != 1 || publicFirst.Leads[0].Support[0].Label != "joy" || publicFirst.Leads[0].Support[0].Tier != "exact" ||
		len(publicFirst.Leads[0].Pages) != 1 ||
		(publicFirst.Leads[0].DocumentID == doc && (publicFirst.Leads[0].Snippet != "Full original passage" || publicFirst.Leads[0].Pages[0] != 3)) ||
		(publicFirst.Leads[0].DocumentID == otherDoc && (publicFirst.Leads[0].Snippet != "Other full passage" || publicFirst.Leads[0].Pages[0] != 5)) {
		t.Fatal("first exact-taxonomy lead lacked checked winning evidence", searchErr, publicFirst)
	}
	publicSecond, searchErr := store.ContinueExactTaxonomy(ctx, owner, *publicFirst.NextCursor)
	if searchErr != nil || len(publicSecond.Leads) != 1 || publicSecond.NextCursor != nil ||
		len(publicSecond.Leads[0].Support) != 1 || publicSecond.Leads[0].Support[0].Label != "joy" {
		t.Fatal("cursor lost exact winning passage support", searchErr, publicSecond)
	}
	publicWindow, lookupErr := store.Lookup(ctx, owner, *publicFirst.NextCursor)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1`, publicWindow.id); err != nil {
		t.Fatal(err)
	}
	created, err := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if err != nil || len(created.first.items) != 1 || len(created.first.metadata) != 1 ||
		len(created.first.excerpts) != 1 || created.nextTicket == "" {
		t.Fatal("checked original rank was not committed with first display", err)
	}
	var sealed []byte
	var sealedFormat string
	var windowID uuid.UUID
	var expiry time.Time
	var queryFingerprint []byte
	if err := db.QueryRow(ctx, `SELECT id,taxonomy_mapping_format,taxonomy_mapping_sealed,expires_at,query_fingerprint FROM discovery_result_windows WHERE user_id=$1`, owner).
		Scan(&windowID, &sealedFormat, &sealed, &expiry, &queryFingerprint); err != nil || sealedFormat != "aes256gcm-v1" || len(sealed) < 29 || len(queryFingerprint) != 32 {
		t.Fatal("checked rank and sealed mapping were not stored together", err)
	}
	mapping, err := canonicalTaxonomyCursorMapping(plan)
	if err != nil {
		t.Fatal(err)
	}
	var queryFP [32]byte
	copy(queryFP[:], queryFingerprint)
	context := taxonomyMappingSealContext{owner: owner, windowID: windowID, scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion,
		queryFingerprint: queryFP, expiresAt: expiry}
	if got, openErr := openTaxonomyCursorMapping(store.MappingKey, context, time.Now(), sealed); openErr != nil || !reflect.DeepEqual(got, mapping) {
		t.Fatal("stored mapping failed authenticated recovery", openErr)
	}
	for _, forbidden := range []string{"letters about joy", "RequestedTerm", "private full segment", "Private letter", "joy", "emotion"} {
		if bytes.Contains(sealed, []byte(forbidden)) {
			t.Fatal("plaintext entered sealed window")
		}
	}
	rotated := bytes.Repeat([]byte{12}, 32)
	if got, openErr := openTaxonomyCursorMapping(rotated, context, time.Now(), sealed); !errors.Is(openErr, ErrAutomaticWindowInvalid) || len(got) != 0 {
		t.Fatal("rotated key accepted sealed mapping", openErr)
	}
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 1
	if got, openErr := openTaxonomyCursorMapping(store.MappingKey, context, time.Now(), tampered); !errors.Is(openErr, ErrAutomaticWindowInvalid) || len(got) != 0 {
		t.Fatal("tampered mapping accepted", openErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_sealed=$2 WHERE id=$1`, windowID, tampered); err != nil {
		t.Fatal(err)
	}
	var storedTampered []byte
	if err := db.QueryRow(ctx, `SELECT taxonomy_mapping_sealed FROM discovery_result_windows WHERE id=$1`, windowID).Scan(&storedTampered); err != nil {
		t.Fatal(err)
	}
	if got, openErr := openTaxonomyCursorMapping(store.MappingKey, context, time.Now(), storedTampered); !errors.Is(openErr, ErrAutomaticWindowInvalid) || len(got) != 0 {
		t.Fatal("corrupted stored mapping accepted", openErr)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("corrupt stored seal produced page", readErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_sealed=$2 WHERE id=$1`, windowID, sealed); err != nil {
		t.Fatal(err)
	}
	for ordinal, item := range twoDisplayed.items {
		var saved []byte
		if err := db.QueryRow(ctx, `SELECT classified_rank_fingerprint FROM discovery_result_window_items
 WHERE document_id=$1 AND ordinal=$2`, item.ref.documentID, ordinal).Scan(&saved); err != nil || !bytes.Equal(saved, item.rankFingerprint[:]) {
			t.Fatal("saved rank is not original keyed witness", ordinal, err)
		}
	}
	checkSaved := func(as uuid.UUID) error {
		t.Helper()
		checkTx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer checkTx.Rollback(ctx)
		window, err := store.lookupWindowTx(ctx, checkTx, as, created.nextTicket)
		if err != nil {
			return err
		}
		return store.checkSavedOriginalTaxonomyEvidenceTx(ctx, checkTx, window)
	}
	checkWithPlan := func(as uuid.UUID, supplied AutomaticCriteriaPlan) error {
		t.Helper()
		checkTx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer checkTx.Rollback(ctx)
		window, err := store.lookupWindowTx(ctx, checkTx, as, created.nextTicket)
		if err != nil {
			return err
		}
		return store.checkOriginalTaxonomyWithPlanTx(ctx, checkTx, window, supplied)
	}
	checkedPage, err := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket)
	if err != nil || len(checkedPage.metadata) != 1 || len(checkedPage.excerpts) != 1 || len(checkedPage.sources) != 1 ||
		checkedPage.metadata[0].DocumentID != twoRanks[1].documentID || checkedPage.excerpts[0].DocumentID != twoRanks[1].documentID || checkedPage.nextTicket != "" {
		t.Fatal("ticket-only page did not return only current second-ordinal evidence", err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_window_items SET classified_rank_fingerprint=NULL WHERE window_id=$1 AND ordinal=0`, windowID); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("missing original rank witness produced taxonomy page", readErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_window_items SET classified_rank_fingerprint=$2 WHERE window_id=$1 AND ordinal=0`, windowID, twoDisplayed.items[0].rankFingerprint[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format=NULL,taxonomy_mapping_sealed=NULL WHERE id=$1`, windowID); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("old window with absent mapping produced taxonomy page", readErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format='aes256gcm-v1',taxonomy_mapping_sealed=$2 WHERE id=$1`, windowID, sealed); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, uuid.New(), created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("foreign owner got a taxonomy page", readErr)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, "invalid-ticket"); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("forged ticket got a taxonomy page", readErr)
	}
	rotatedStore := store
	rotatedStore.MappingKey = bytes.Repeat([]byte{15}, 32)
	if leaked, readErr := rotatedStore.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("rotated mapping key got a taxonomy page", readErr)
	}
	rotatedStore = store
	rotatedStore.FingerprintKey = bytes.Repeat([]byte{16}, 32)
	if leaked, readErr := rotatedStore.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("rotated fingerprint key got a taxonomy page", readErr)
	}
	if err := checkSaved(owner); err != nil {
		t.Fatal("unchanged saved rank failed private equality check", err)
	}
	if err := checkWithPlan(owner, plan); err != nil {
		t.Fatal("original plan rejected", err)
	}
	wrongPlan := plan
	wrongPlan.Query = "different private query"
	if err := checkWithPlan(owner, wrongPlan); !errors.Is(err, ErrAutomaticWindowInvalid) {
		t.Fatal("substituted plan escaped", err)
	}
	if err := store.checkOriginalTaxonomyAndInvalidate(ctx, owner, created.nextTicket, wrongPlan); !errors.Is(err, ErrAutomaticWindowInvalid) {
		t.Fatal("wrong supplied plan was not refused", err)
	}
	if err := checkSaved(owner); err != nil {
		t.Fatal("wrong plan invalidated valid window", err)
	}
	if err := store.checkOriginalTaxonomyAndInvalidate(ctx, uuid.New(), created.nextTicket, plan); !errors.Is(err, ErrAutomaticWindowInvalid) {
		t.Fatal("foreign owner reached plan-bound invalidation", err)
	}
	if err := store.checkOriginalTaxonomyAndInvalidate(ctx, owner, created.nextTicket, plan); err != nil {
		t.Fatal("unchanged full rank failed private invalidation check", err)
	}
	if err := checkSaved(uuid.New()); !errors.Is(err, ErrAutomaticWindowInvalid) {
		t.Fatal("foreign ticket accepted", err)
	}
	// A revocation committed after lookup's repeatable-read snapshot does
	// not rewrite that in-flight read; the next ticket read observes it and
	// invalidates before returning any stale evidence.
	inflight, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if createErr != nil || inflight.nextTicket == "" {
		t.Fatal("inflight fixture missing", createErr)
	}
	inflightTx, beginErr := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if beginErr != nil {
		t.Fatal(beginErr)
	}
	defer inflightTx.Rollback(ctx)
	inflightWindow, lookupErr := store.lookupWindowTx(ctx, inflightTx, owner, inflight.nextTicket)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, twoRanks[0].documentID, owner); err != nil {
		t.Fatal(err)
	}
	if consistent, readErr := store.checkCurrentTaxonomyPageTx(ctx, inflightTx, inflightWindow); readErr != nil || len(consistent.metadata) != 1 {
		t.Fatal("inflight snapshot was not consistent", readErr)
	}
	if err := inflightTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, inflight.nextTicket); !errors.Is(readErr, ErrStructuredEvidenceChanged) || len(leaked.metadata) != 0 {
		t.Fatal("revocation after snapshot escaped next checked read", readErr)
	}
	if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, twoRanks[0].documentID, owner); err != nil {
		t.Fatal(err)
	}
	// Each fresh ticket is checked against ALL ordinals. Every changed case
	// invalidates just that window, returns no partial page, and cannot be
	// reopened after the underlying data is restored.
	type edit struct {
		sql  string
		args []any
	}
	for _, tc := range []struct {
		name            string
		change, restore edit
	}{
		{"earlier revocation", edit{`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, []any{twoRanks[0].documentID, owner}},
			edit{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{twoRanks[0].documentID, owner}}},
		{"later revocation", edit{`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, []any{twoRanks[1].documentID, owner}},
			edit{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{twoRanks[1].documentID, owner}}},
		{"earlier page citation", edit{`UPDATE pages SET page_number=4 WHERE id=$1`, []any{page}},
			edit{`UPDATE pages SET page_number=3 WHERE id=$1`, []any{page}}},
		{"later page citation", edit{`UPDATE pages SET page_number=6 WHERE id=$1`, []any{page2}},
			edit{`UPDATE pages SET page_number=5 WHERE id=$1`, []any{page2}}},
		{"selected full content", edit{`UPDATE document_segments SET content='Edited full original passage' WHERE id=$1`, []any{selected}},
			edit{`UPDATE document_segments SET content='Full original passage' WHERE id=$1`, []any{selected}}},
		{"selected theme", edit{`UPDATE segment_classifications SET themes='[]' WHERE segment_id=$1`, []any{segment2}},
			edit{`UPDATE segment_classifications SET themes='["family_life"]' WHERE segment_id=$1`, []any{segment2}}},
		{"competing label", edit{`UPDATE segment_classifications SET themes='["family_life"]' WHERE segment_id=$1`, []any{competitor}},
			edit{`UPDATE segment_classifications SET themes='[]' WHERE segment_id=$1`, []any{competitor}}},
		{"later metadata", edit{`UPDATE documents SET title='Changed private title' WHERE id=$1`, []any{otherDoc}},
			edit{`UPDATE documents SET title='Other private letter' WHERE id=$1`, []any{otherDoc}}},
	} {
		fresh, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
		if createErr != nil || fresh.nextTicket == "" {
			t.Fatal("fresh window unavailable", tc.name, createErr)
		}
		if _, changeErr := db.Exec(ctx, tc.change.sql, tc.change.args...); changeErr != nil {
			t.Fatal(tc.name, changeErr)
		}
		if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, fresh.nextTicket); !errors.Is(readErr, ErrStructuredEvidenceChanged) ||
			len(leaked.metadata) != 0 || len(leaked.excerpts) != 0 || len(leaked.sources) != 0 || leaked.nextTicket != "" {
			t.Fatal("changed evidence escaped checked page", tc.name, readErr)
		}
		if _, restoreErr := db.Exec(ctx, tc.restore.sql, tc.restore.args...); restoreErr != nil {
			t.Fatal(tc.name, restoreErr)
		}
		if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, fresh.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
			t.Fatal("restored evidence reopened invalidated rank", tc.name, readErr)
		}
		if still, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); readErr != nil || len(still.metadata) != 1 {
			t.Fatal("other unchanged window was invalidated", tc.name, readErr)
		}
	}
	sourceWindow, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if createErr != nil || sourceWindow.nextTicket == "" {
		t.Fatal("source revision test window unavailable", createErr)
	}
	storedSource, lookupErr := store.Lookup(ctx, owner, sourceWindow.nextTicket)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_window_items SET classified_run_id=$2 WHERE window_id=$1 AND ordinal=0`, storedSource.id, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, sourceWindow.nextTicket); !errors.Is(readErr, ErrStructuredEvidenceChanged) || len(leaked.metadata) != 0 {
		t.Fatal("changed saved source ID escaped rank comparison", readErr)
	}
	// A failure on a later item must roll back the parent and earlier item,
	// not return a ticket or a partial original-rank window.
	if _, err := db.Exec(ctx, `ALTER TABLE discovery_result_window_items ADD CONSTRAINT reject_second_original CHECK (ordinal <> 1) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if partial, err := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1); err == nil || partial.nextTicket != "" || len(partial.first.items) != 0 {
		t.Fatal("failed later ordinal committed a partial original window", err)
	}
	var windowCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, owner).Scan(&windowCount); err != nil || windowCount != 1 {
		t.Fatal("failed insertion changed committed window count", windowCount, err)
	}
	var remainingSeal []byte
	if err := db.QueryRow(ctx, `SELECT taxonomy_mapping_sealed FROM discovery_result_windows WHERE id=$1`, windowID).Scan(&remainingSeal); err != nil || !bytes.Equal(remainingSeal, sealed) {
		t.Fatal("failed insertion altered original sealed mapping", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_items WHERE classified_rank_fingerprint IS NOT NULL`).Scan(&windowCount); err != nil || windowCount != 2 {
		t.Fatal("failed later ordinal left partial rank rows", windowCount, err)
	}
	for _, revoked := range []uuid.UUID{twoRanks[0].documentID, twoRanks[1].documentID} {
		if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, revoked, owner); err != nil {
			t.Fatal(err)
		}
		if leaked, err := read(owner, twoRanks); !errors.Is(err, ErrStructuredEvidenceChanged) || len(leaked.items) != 0 {
			t.Fatal("revoked ordinal escaped full-order display check", revoked, err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO document_permissions VALUES ($1,$2)`, revoked, owner); err != nil {
			t.Fatal(err)
		}
		if err := checkSaved(owner); err != nil {
			t.Fatal("restored unchanged order failed", err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["war"]' WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	if err := checkSaved(owner); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("competing-label edit escaped saved rank check", err)
	}
	if err := checkWithPlan(owner, plan); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("competing-label edit escaped plan recheck", err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='[]' WHERE segment_id=$1`, competitor); err != nil {
		t.Fatal(err)
	}
	if err := checkSaved(owner); err != nil {
		t.Fatal("restored competitor failed", err)
	}
	if _, err := db.Exec(ctx, `ALTER TABLE discovery_result_window_items DROP CONSTRAINT reject_second_original`); err != nil {
		t.Fatal(err)
	}
	candidateWindow, err := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if err != nil || candidateWindow.nextTicket == "" {
		t.Fatal("new candidate-test window not created", err)
	}
	// A new authorized matching candidate does NOT change either saved run.
	// This counterexample is why the helper cannot authorize a cursor page.
	newDoc, trans3, norm3, segRun3, run3, segment3, first3, last3, page3 :=
		uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'New eligible letter','letter',NULL,NULL,$2,'uploaded','visual')`, []any{newDoc, stamp}},
		{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{newDoc, owner}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded',$3)`, []any{trans3, newDoc, stamp}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded',$4)`, []any{norm3, newDoc, trans3, stamp}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded',$4,1)`, []any{segRun3, newDoc, norm3, stamp}},
		{`INSERT INTO classification_runs VALUES ($1,$2,$3,'succeeded',$4,1,'emotions-v2','themes-v2','config-v1')`, []any{run3, newDoc, segRun3, stamp}},
		{`INSERT INTO document_spans VALUES ($1,$3,0),($2,$3,1)`, []any{first3, last3, trans3}},
		{`INSERT INTO document_segments VALUES ($1,$2,'New full passage',$3,$4)`, []any{segment3, segRun3, first3, last3}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,encode(sha256(convert_to('New full passage','UTF8')),'hex'),'["joy"]','','[]')`, []any{uuid.New(), run3, segment3}},
		{`INSERT INTO pages VALUES ($1,$2,6)`, []any{page3, newDoc}},
		{`INSERT INTO page_spans VALUES ($1,$2)`, []any{page3, first3}},
	} {
		if _, err := db.Exec(ctx, row.sql, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	freshRankTx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer freshRankTx.Rollback(ctx)
	freshRanks, err := rankOriginalTaxonomyOnlyTx(ctx, freshRankTx, owner, plan, key)
	if err != nil || len(freshRanks) != 3 {
		t.Fatal("new candidate did not change current result set", err)
	}
	if err := freshRankTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	three, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if createErr != nil || three.nextTicket == "" {
		t.Fatal("three-document pagination window missing", createErr)
	}
	secondPage, readErr := store.readCurrentTaxonomyPage(ctx, owner, three.nextTicket)
	if readErr != nil || len(secondPage.metadata) != 1 || secondPage.metadata[0].DocumentID != freshRanks[1].documentID || secondPage.nextTicket == "" {
		t.Fatal("second checked ordinal or next hash missing", readErr)
	}
	repeated, readErr := store.readCurrentTaxonomyPage(ctx, owner, three.nextTicket)
	if readErr != nil || repeated.nextTicket != secondPage.nextTicket || !reflect.DeepEqual(repeated.metadata, secondPage.metadata) {
		t.Fatal("repeated cursor position changed checked page", readErr)
	}
	thirdPage, readErr := store.readCurrentTaxonomyPage(ctx, owner, secondPage.nextTicket)
	if readErr != nil || len(thirdPage.metadata) != 1 || thirdPage.metadata[0].DocumentID != freshRanks[2].documentID || thirdPage.nextTicket != "" {
		t.Fatal("third checked ordinal changed bounded order", readErr)
	}
	threeWindow, lookupErr := store.Lookup(ctx, owner, three.nextTicket)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1 AND user_id=$2`, threeWindow.id, owner); err != nil {
		t.Fatal(err)
	}
	if err := checkSaved(owner); err != nil {
		t.Fatal("saved equality unexpectedly covered new candidate", err)
	}
	if err := checkWithPlan(owner, plan); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("new eligible candidate escaped full plan-bound rerank", err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, candidateWindow.nextTicket); !errors.Is(readErr, ErrStructuredEvidenceChanged) ||
		len(leaked.metadata) != 0 || len(leaked.excerpts) != 0 || leaked.nextTicket != "" {
		t.Fatal("newly eligible document escaped private ticket-only rank check", readErr)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, candidateWindow.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("new candidate window ticket survived invalidation", readErr)
	}
	if err := checkSaved(owner); err != nil {
		t.Fatal("invalidation removed another window", err)
	}
	// Changing the classification of a later saved ordinal must invalidate
	// the full private equality check even when its excerpt is unchanged.
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["war"]' WHERE segment_id=$1`, twoRanks[1].selectedSegmentID); err != nil {
		t.Fatal(err)
	}
	if err := checkSaved(owner); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("later label edit escaped saved rank equality", err)
	}
	if err := checkWithPlan(owner, plan); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("later label edit escaped rerank", err)
	}
	for _, sql := range []string{
		`CREATE FUNCTION reject_discovery_window_delete() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'forced delete failure'; END$$`,
		`CREATE TRIGGER reject_discovery_window_delete BEFORE DELETE ON discovery_result_windows FOR EACH ROW EXECUTE FUNCTION reject_discovery_window_delete()`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); readErr == nil || errors.Is(readErr, ErrStructuredEvidenceChanged) ||
		len(leaked.metadata) != 0 || len(leaked.excerpts) != 0 || leaked.nextTicket != "" {
		t.Fatal("failed deletion returned page or claimed durable restart", readErr)
	}
	if err := checkSaved(owner); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("failed deletion unexpectedly removed window", err)
	}
	if _, err := db.Exec(ctx, `DROP TRIGGER reject_discovery_window_delete ON discovery_result_windows`); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, created.nextTicket); !errors.Is(readErr, ErrStructuredEvidenceChanged) ||
		len(leaked.metadata) != 0 || len(leaked.excerpts) != 0 || leaked.nextTicket != "" {
		t.Fatal("changed complete rank did not durably invalidate window", readErr)
	}
	if err := checkSaved(owner); !errors.Is(err, ErrAutomaticWindowInvalid) {
		t.Fatal("invalidated ticket was still accepted", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&windowCount); err != nil || windowCount != 0 {
		t.Fatal("cursor hashes survived window invalidation", windowCount, err)
	}
	expired, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if createErr != nil || expired.nextTicket == "" {
		t.Fatal("expiry fixture missing", createErr)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET created_at=now()-interval '17 minutes',expires_at=now()-interval '2 minutes' WHERE user_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, expired.nextTicket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 || leaked.nextTicket != "" {
		t.Fatal("expired taxonomy cursor produced page", readErr)
	}
	unavailable, createErr := store.createOriginalTaxonomyWindow(ctx, owner, plan, 1)
	if createErr != nil || unavailable.nextTicket == "" {
		t.Fatal("dependency-failure fixture missing", createErr)
	}
	unavailableWindow, lookupErr := store.Lookup(ctx, owner, unavailable.nextTicket)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if _, err := db.Exec(ctx, `DROP TABLE page_spans`); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, owner, unavailable.nextTicket); readErr == nil ||
		errors.Is(readErr, ErrStructuredEvidenceChanged) || len(leaked.metadata) != 0 || len(leaked.excerpts) != 0 || leaked.nextTicket != "" {
		t.Fatal("dependency failure returned page or false restart", readErr)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE id=$1`, unavailableWindow.id).Scan(&windowCount); err != nil || windowCount != 1 {
		t.Fatal("dependency outage was mistaken for checked evidence change", windowCount, err)
	}
}
