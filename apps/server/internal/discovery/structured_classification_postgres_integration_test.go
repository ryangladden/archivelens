package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestClassificationEvidenceUsesOnlyCurrentCompatiblePermittedSegments(t *testing.T) {
	url := os.Getenv("ARCHIVELENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ARCHIVELENS_TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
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
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,upload_state text,medium text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,emotion_taxonomy_version text,theme_taxonomy_version text,updated_at timestamptz,taxonomy_manifest jsonb)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,ordinal integer,content text,first_span_id uuid,last_span_id uuid)`,
		`CREATE TEMP TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other, document, hiddenDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	transcription := uuid.New()
	oldNorm, currentNorm, oldSeg, currentSeg, oldClass, currentClass, invalidClass := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	currentSegment, oldSegment, badHashSegment := uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO documents VALUES ($1,'uploaded','visual'),($2,'uploaded','visual')`, []any{document, hiddenDoc}},
		{`INSERT INTO document_permissions VALUES ($1,$2),($3,$4)`, []any{document, user, hiddenDoc, other}},
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{transcription, document}},
		{`INSERT INTO normalization_versions VALUES ($1,$3,$4,'succeeded','2026-01-01'),($2,$3,$4,'succeeded','2026-02-01')`, []any{oldNorm, currentNorm, document, transcription}},
		{`INSERT INTO segmentation_runs VALUES ($1,$3,$4,'succeeded','2026-01-01'),($2,$3,$5,'succeeded','2026-02-01')`, []any{oldSeg, currentSeg, document, oldNorm, currentNorm}},
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,status,emotion_taxonomy_version,theme_taxonomy_version,updated_at,taxonomy_manifest) VALUES
          ($1,$4,$5,'succeeded','emotions-v2','themes-v2','2026-01-01',$7::jsonb),
          ($2,$4,$6,'succeeded','emotions-v2','themes-v2','2026-02-01',$7::jsonb),
          ($3,$4,$6,'failed','emotions-v2','themes-v2','2026-04-01',$7::jsonb)`, []any{oldClass, currentClass, invalidClass, document, oldSeg, currentSeg,
			`{"emotions":{"joy":"legacy","excited":"legacy"},"themes":{"family_life":"legacy"},"complete":{"emotions":{"joy":"legacy"},"themes":{"family_life":"legacy"}}}`}},
		{`INSERT INTO document_segments VALUES ($1,$4,0,'old text',$6,$6),($2,$5,0,'current text',$7,$7),($3,$5,1,'other text',$8,$8)`, []any{oldSegment, currentSegment, badHashSegment, oldSeg, currentSeg, uuid.New(), uuid.New(), uuid.New()}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	hash := func(text string) string { sum := sha256.Sum256([]byte(text)); return fmt.Sprintf("%x", sum) }
	for _, entry := range []struct {
		run, segment uuid.UUID
		hash         string
	}{
		{oldClass, oldSegment, hash("old text")}, {currentClass, currentSegment, hash("current text")}, {currentClass, badHashSegment, hash("stale text")},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,$3,'["joy"]','excited','["family_life"]')`, entry.run, entry.segment, entry.hash); err != nil {
			t.Fatal(err)
		}
	}
	hiddenTrans, hiddenNorm, hiddenSeg, hiddenClass, hiddenSegment, hiddenSpan := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{hiddenTrans, hiddenDoc}},
		{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{hiddenNorm, hiddenDoc, hiddenTrans}},
		{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{hiddenSeg, hiddenDoc, hiddenNorm}},
		{`INSERT INTO classification_runs (id,document_id,segmentation_run_id,status,emotion_taxonomy_version,theme_taxonomy_version,updated_at,taxonomy_manifest) VALUES ($1,$2,$3,'succeeded','emotions-v2','themes-v2','2026-01-01',$4::jsonb)`, []any{hiddenClass, hiddenDoc, hiddenSeg,
			`{"emotions":{"joy":"legacy","excited":"legacy"},"themes":{"family_life":"legacy"},"complete":{"emotions":{"joy":"legacy"},"themes":{"family_life":"legacy"}}}`}},
		{`INSERT INTO document_segments VALUES ($1,$2,0,'hidden text',$3,$3)`, []any{hiddenSegment, hiddenSeg, hiddenSpan}},
		{`INSERT INTO segment_classifications VALUES ($1,$2,$3,'["joy"]','excited','["family_life"]')`, []any{hiddenClass, hiddenSegment, hash("hidden text")}},
	} {
		if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
			t.Fatal(err)
		}
	}
	store := PostgresClassifiedEvidence{DB: db}
	query := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{document, hiddenDoc}, Emotions: []string{"joy", "excited"}, Themes: []string{"family_life"}}
	got, err := store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 1 || got[0].DocumentID != document || len(got[0].Segments) != 1 || got[0].Limited ||
		got[0].Segments[0].SegmentID != currentSegment || got[0].Segments[0].ClassificationRunID != currentClass ||
		len(got[0].Segments[0].Emotions) != 2 || len(got[0].Segments[0].Themes) != 1 {
		t.Fatalf("stale/hidden/invalid classification leaked or current evidence missing: %v %+v", err, got)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET theme_taxonomy_version='themes-v3',taxonomy_manifest=jsonb_set(taxonomy_manifest,'{themes,decisions_and_tradeoffs}','"legacy"'::jsonb,true) WHERE id=$1`, currentClass); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='[\"decisions_and_tradeoffs\"]' WHERE classification_run_id=$1 AND segment_id=$2`, currentClass, currentSegment); err != nil {
		t.Fatal(err)
	}
	newThemeEvidence, err := store.LoadClassifiedEvidence(ctx, user, ClassificationEvidenceQuery{
		DocumentIDs: []uuid.UUID{document}, Themes: []string{"decisions_and_tradeoffs"}})
	if err != nil || len(newThemeEvidence) != 1 || len(newThemeEvidence[0].Segments) != 1 ||
		newThemeEvidence[0].Segments[0].Themes[0] != "decisions_and_tradeoffs" {
		t.Fatalf("v3 theme evidence was not loaded from its matching run: %v %+v", err, newThemeEvidence)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET theme_taxonomy_version='themes-v2' WHERE id=$1`, currentClass); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='[\"family_life\"]' WHERE classification_run_id=$1 AND segment_id=$2`, currentClass, currentSegment); err != nil {
		t.Fatal(err)
	}
	hiddenResult, err := store.LoadClassifiedEvidence(ctx, other, ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{document, hiddenDoc}, Emotions: []string{"joy"}})
	if err != nil || len(hiddenResult) != 1 || hiddenResult[0].DocumentID != hiddenDoc {
		t.Fatalf("hidden fixture did not prove document permission filtering: %v", err)
	}
	newerTrans := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-05-01')`, newerTrans, document); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 0 {
		t.Fatalf("older transcript's classification reused after new transcription: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE transcription_versions SET status='failed' WHERE id=$1`, newerTrans); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET status='succeeded',theme_taxonomy_version='themes-v1' WHERE id=$1`, invalidClass); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 0 {
		t.Fatalf("older taxonomy-compatible run silently reused: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET status='failed' WHERE id=$1`, invalidClass); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE normalization_versions SET updated_at='2026-05-01' WHERE id=$1`, oldNorm); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 1 || got[0].Segments[0].SegmentID != oldSegment {
		t.Fatalf("current normalization revision not selected: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE normalization_versions SET updated_at='2026-01-01' WHERE id=$1`, oldNorm); err != nil {
		t.Fatal(err)
	}
	for i := 2; i < 6; i++ {
		id, span := uuid.New(), uuid.New()
		content := fmt.Sprintf("current %d", i)
		if _, err := db.Exec(ctx, `INSERT INTO document_segments VALUES ($1,$2,$3,$4,$5,$5)`, id, currentSeg, i, content, span); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,$3,'["joy"]','','[]')`, currentClass, id, hash(content)); err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 1 || len(got[0].Segments) != maxClassifiedSegmentsPerDocument || !got[0].Limited {
		t.Fatalf("matching current passage cap not marked: %v", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadClassifiedEvidence(ctx, user, query)
	if err != nil || len(got) != 0 {
		t.Fatalf("revoked document leaked classified evidence: %v", err)
	}
}
