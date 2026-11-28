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

func TestCurrentClassificationStatusDistinguishesVerifiedNonmatchFromUnknown(t *testing.T) {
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
		`CREATE TEMP TABLE documents (id uuid PRIMARY KEY,upload_state text,medium text,updated_at timestamptz DEFAULT now(),document_date date,document_date_precision text)`,
		`CREATE TEMP TABLE document_permissions (document_id uuid,user_id uuid)`,
		`CREATE TEMP TABLE transcription_versions (id uuid PRIMARY KEY,document_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE normalization_versions (id uuid PRIMARY KEY,document_id uuid,transcription_version_id uuid,status text,updated_at timestamptz)`,
		`CREATE TEMP TABLE segmentation_runs (id uuid PRIMARY KEY,document_id uuid,normalization_version_id uuid,status text,updated_at timestamptz,expected_segment_count integer)`,
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY,document_id uuid,segmentation_run_id uuid,status text,updated_at timestamptz,expected_segment_count integer,emotion_taxonomy_version text,theme_taxonomy_version text,taxonomy_manifest jsonb)`,
		`CREATE TEMP TABLE document_segments (id uuid PRIMARY KEY,segmentation_run_id uuid,ordinal integer,first_span_id uuid,last_span_id uuid,content text)`,
		`CREATE TEMP TABLE segment_classifications (classification_run_id uuid,segment_id uuid,content_sha256 text,base_emotions jsonb,secondary_emotion text,themes jsonb)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	user, other := uuid.New(), uuid.New()
	matched, negative, incomplete, noRun, hidden := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	type fixture struct{ doc, run, seg, trans uuid.UUID }
	fixtures := map[uuid.UUID]fixture{}
	add := func(document, owner uuid.UUID, labels string, missing, withoutRun bool, versions ...string) {
		t.Helper()
		trans, norm, seg, run, segment := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		fixtures[document] = fixture{document, run, segment, trans}
		for _, entry := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO documents VALUES ($1,'uploaded','visual')`, []any{document}},
			{`INSERT INTO document_permissions VALUES ($1,$2)`, []any{document, owner}},
			{`INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-01-01')`, []any{trans, document}},
			{`INSERT INTO normalization_versions VALUES ($1,$2,$3,'succeeded','2026-01-01')`, []any{norm, document, trans}},
			{`INSERT INTO segmentation_runs VALUES ($1,$2,$3,'succeeded','2026-01-01',1)`, []any{seg, document, norm}},
			{`INSERT INTO document_segments VALUES ($1,$2,0,$3,$3,'unchanged text')`, []any{segment, seg, uuid.New()}},
		} {
			if _, err := db.Exec(ctx, entry.sql, entry.args...); err != nil {
				t.Fatal(err)
			}
		}
		if withoutRun {
			return
		}
		themeVersion := "themes-v2"
		if len(versions) > 0 {
			themeVersion = versions[0]
		}
		emotions := `{"joy":"legacy","sadness":"legacy","surprise":"legacy"}`
		themes := `{"family_life":"legacy","education_learning":"legacy","war_military_service":"legacy"}`
		complete := `{"emotions":{"joy":"legacy","sadness":"legacy"},"themes":{"family_life":"legacy","education_learning":"legacy"}}`
		if themeVersion == "themes-v3" {
			themes = `{"family_life":"legacy","education_learning":"legacy","war_military_service":"legacy","decisions_and_tradeoffs":"legacy"}`
			complete = `{"emotions":{"joy":"legacy","sadness":"legacy"},"themes":{"family_life":"legacy","education_learning":"legacy","decisions_and_tradeoffs":"legacy"}}`
		}
		manifest := fmt.Sprintf(`{"version":0,"hash":"legacy","emotions":%s,"themes":%s,"complete":%s}`, emotions, themes, complete)
		if _, err := db.Exec(ctx, `INSERT INTO classification_runs (id,document_id,segmentation_run_id,status,updated_at,expected_segment_count,emotion_taxonomy_version,theme_taxonomy_version,taxonomy_manifest) VALUES ($1,$2,$3,'succeeded','2026-01-01',1,'emotions-v2',$4,$5::jsonb)`, run, document, seg, themeVersion, manifest); err != nil {
			t.Fatal(err)
		}
		if missing {
			return
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte("unchanged text")))
		if _, err := db.Exec(ctx, `INSERT INTO segment_classifications VALUES ($1,$2,$3,$4,'','[]')`, run, segment, hash, labels); err != nil {
			t.Fatal(err)
		}
	}
	add(matched, user, `["joy"]`, false, false)
	newThemeDocument := uuid.New()
	add(newThemeDocument, user, `["joy"]`, false, false, "themes-v3")
	add(negative, user, `["sadness"]`, false, false)
	add(incomplete, user, `["joy"]`, true, false)
	add(noRun, user, `["joy"]`, false, true)
	add(hidden, other, `["joy"]`, false, false)
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET secondary_emotion='surprise',themes='["family_life"]' WHERE classification_run_id=$1`, fixtures[matched].run); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET themes='["decisions_and_tradeoffs"]' WHERE classification_run_id=$1`, fixtures[newThemeDocument].run); err != nil {
		t.Fatal(err)
	}
	store := PostgresClassifiedEvidence{DB: db}
	q := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{matched, negative, incomplete, noRun, hidden}, Emotions: []string{"joy"}}
	load := func(owner uuid.UUID) map[uuid.UUID]string {
		t.Helper()
		rows, err := store.LoadClassificationStatus(ctx, owner, q)
		if err != nil {
			t.Fatal(err)
		}
		result := map[uuid.UUID]string{}
		for _, row := range rows {
			result[row.DocumentID] = row.Status
		}
		return result
	}
	perCriterion := func() map[uuid.UUID]map[string]string {
		t.Helper()
		perLabel, err := store.LoadClassificationCriteria(ctx, user, ClassificationEvidenceQuery{
			DocumentIDs: q.DocumentIDs, Emotions: []string{"joy", "sadness", "surprise", "excited"}, Themes: []string{"family_life", "education_learning", "war_military_service"}})
		if err != nil {
			t.Fatal(err)
		}
		result := map[uuid.UUID]map[string]string{}
		for _, item := range perLabel {
			if result[item.DocumentID] == nil {
				result[item.DocumentID] = map[string]string{}
			}
			key := string(item.Criterion) + ":" + item.Label
			if _, exists := result[item.DocumentID][key]; exists {
				t.Fatal("duplicate classification criterion", key)
			}
			result[item.DocumentID][key] = item.Status
		}
		return result
	}
	criteria := perCriterion()
	if len(criteria) != 4 || len(criteria[matched]) != 7 || criteria[hidden] != nil ||
		criteria[matched]["emotion:joy"] != "matched" || criteria[matched]["emotion:surprise"] != "matched" ||
		criteria[matched]["emotion:excited"] != "unknown" || criteria[matched]["emotion:sadness"] != "not_matched" || criteria[matched]["theme:family_life"] != "matched" ||
		criteria[matched]["theme:education_learning"] != "not_matched" || criteria[matched]["theme:war_military_service"] != "unknown" ||
		criteria[negative]["emotion:sadness"] != "matched" || criteria[negative]["emotion:surprise"] != "unknown" || criteria[negative]["theme:family_life"] != "not_matched" || criteria[negative]["theme:war_military_service"] != "unknown" ||
		criteria[incomplete]["emotion:joy"] != "unknown" || criteria[noRun]["emotion:joy"] != "unknown" {
		t.Fatalf("per-label coverage inferred from incomplete or hidden evidence: %+v", criteria)
	}
	joyOrNew := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{matched}, Emotions: []string{"joy", "excited"}}
	joyOrNewStatus, err := store.LoadClassificationStatus(ctx, user, joyOrNew)
	joyOrNewCriteria, criteriaErr := store.LoadClassificationCriteria(ctx, user, joyOrNew)
	joyOrNewByLabel := map[string]string{}
	for _, item := range joyOrNewCriteria {
		joyOrNewByLabel[item.Label] = item.Status
	}
	if err != nil || criteriaErr != nil || len(joyOrNewStatus) != 1 || joyOrNewStatus[0].Status != "matched" ||
		len(joyOrNewCriteria) != 2 || joyOrNewByLabel["joy"] != "matched" || joyOrNewByLabel["excited"] != "unknown" {
		t.Fatalf("OR status did not preserve positive joy and unknown new label: %v %v %+v", err, criteriaErr, joyOrNewCriteria)
	}
	joyOrNewEvidence, err := store.LoadClassifiedEvidence(ctx, user, joyOrNew)
	if err != nil || len(joyOrNewEvidence) != 1 || len(joyOrNewEvidence[0].Segments) != 1 || len(joyOrNewEvidence[0].Segments[0].Emotions) != 1 || joyOrNewEvidence[0].Segments[0].Emotions[0] != "joy" {
		t.Fatalf("same-key positive evidence disappeared behind an unassessed OR alternative: %v %+v", err, joyOrNewEvidence)
	}
	joyOrNewCandidates, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: joyOrNew.Emotions})
	if err != nil || !containsUUID(joyOrNewCandidates.Items, matched) {
		t.Fatalf("candidate query did not keep the stored joy match for an OR search: %v %+v", err, joyOrNewCandidates)
	}
	newOnly := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{matched}, Emotions: []string{"excited"}}
	newOnlyStatus, err := store.LoadClassificationStatus(ctx, user, newOnly)
	newOnlyCriteria, criteriaErr := store.LoadClassificationCriteria(ctx, user, newOnly)
	newOnlyEvidence, evidenceErr := store.LoadClassifiedEvidence(ctx, user, newOnly)
	newOnlyCandidates, candidateErr := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Emotions: newOnly.Emotions})
	if err != nil || criteriaErr != nil || evidenceErr != nil || candidateErr != nil || len(newOnlyStatus) != 1 || newOnlyStatus[0].Status != "unknown" ||
		len(newOnlyCriteria) != 1 || newOnlyCriteria[0].Status != "unknown" || len(newOnlyEvidence) != 0 || len(newOnlyCandidates.Items) != 0 {
		t.Fatalf("old run absence became a verified nonmatch for the new label: %v %v %v %v %+v", err, criteriaErr, evidenceErr, candidateErr, newOnlyCriteria)
	}
	fullyAssessedNonmatch := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{negative}, Emotions: []string{"joy"}}
	nonmatchStatus, err := store.LoadClassificationStatus(ctx, user, fullyAssessedNonmatch)
	nonmatchCriteria, criteriaErr := store.LoadClassificationCriteria(ctx, user, fullyAssessedNonmatch)
	if err != nil || criteriaErr != nil || len(nonmatchStatus) != 1 || nonmatchStatus[0].Status != "not_matched" || len(nonmatchCriteria) != 1 || nonmatchCriteria[0].Status != "not_matched" {
		t.Fatalf("complete per-segment assessment did not prove a nonmatch: %v %v %+v", err, criteriaErr, nonmatchCriteria)
	}
	newThemeQuery := ClassificationEvidenceQuery{DocumentIDs: []uuid.UUID{matched, newThemeDocument}, Themes: []string{"decisions_and_tradeoffs"}}
	newThemeStatus, err := store.LoadClassificationStatus(ctx, user, newThemeQuery)
	statusByID := map[uuid.UUID]string{}
	for _, item := range newThemeStatus {
		statusByID[item.DocumentID] = item.Status
	}
	if err != nil || len(statusByID) != 2 || statusByID[matched] != "unknown" || statusByID[newThemeDocument] != "matched" {
		t.Fatalf("new theme accepted v2 as negative evidence or rejected v3 evidence: %v %+v", err, newThemeStatus)
	}
	newThemeCriteria, err := store.LoadClassificationCriteria(ctx, user, newThemeQuery)
	criteriaByID := map[uuid.UUID]string{}
	for _, item := range newThemeCriteria {
		criteriaByID[item.DocumentID] = item.Status
	}
	if err != nil || len(criteriaByID) != 2 || criteriaByID[matched] != "unknown" || criteriaByID[newThemeDocument] != "matched" {
		t.Fatalf("new theme criterion used an incompatible taxonomy run: %v %+v", err, newThemeCriteria)
	}
	newThemeCandidates, err := store.FindClassificationCandidates(ctx, user, ClassificationCandidateQuery{Themes: []string{"decisions_and_tradeoffs"}})
	if err != nil || len(newThemeCandidates.Items) != 1 || newThemeCandidates.Items[0] != newThemeDocument {
		t.Fatalf("new-theme candidate selection accepted v2 evidence or missed v3 evidence: %v %+v", err, newThemeCandidates)
	}
	first := load(user)
	if len(first) != 4 || first[matched] != "matched" || first[negative] != "not_matched" || first[incomplete] != "unknown" || first[noRun] != "unknown" || first[hidden] != "" {
		t.Fatalf("missing data became a negative or hidden data leaked: %+v", first)
	}
	candidates, err := store.FilterCurrentClassifiedCandidates(ctx, user, q)
	if err != nil || len(candidates) != 1 || candidates[0] != matched {
		t.Fatalf("unknown, nonmatching or hidden classification became a candidate: %v %+v", err, candidates)
	}
	if result := load(other); len(result) != 1 || result[hidden] != "matched" {
		t.Fatalf("other user's data leaked: %+v", result)
	}
	if _, err := db.Exec(ctx, `UPDATE segment_classifications SET content_sha256=$1 WHERE classification_run_id=$2`, fmt.Sprintf("%x", sha256.Sum256([]byte("different"))), fixtures[negative].run); err != nil {
		t.Fatal(err)
	}
	if result := load(user); result[negative] != "unknown" || perCriterion()[negative]["emotion:sadness"] != "unknown" {
		t.Fatal("stale hash treated as verified nonmatch")
	}
	if _, err := db.Exec(ctx, `UPDATE classification_runs SET theme_taxonomy_version='themes-v1' WHERE id=$1`, fixtures[matched].run); err != nil {
		t.Fatal(err)
	}
	if result := load(user); result[matched] != "unknown" || perCriterion()[matched]["emotion:joy"] != "unknown" {
		t.Fatal("incompatible taxonomy treated as current")
	}
	newer := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO transcription_versions VALUES ($1,$2,'succeeded','2026-05-01')`, newer, matched); err != nil {
		t.Fatal(err)
	}
	if result := load(user); result[matched] != "unknown" || perCriterion()[matched]["emotion:joy"] != "unknown" {
		t.Fatal("older transcript's classification treated as current")
	}
	if _, err := db.Exec(ctx, `DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, matched, user); err != nil {
		t.Fatal(err)
	}
	if result := load(user); result[matched] != "" || perCriterion()[matched] != nil {
		t.Fatal("revoked document returned classification status")
	}
	candidates, err = store.FilterCurrentClassifiedCandidates(ctx, user, q)
	if err != nil || len(candidates) != 0 {
		t.Fatal("revoked classification remained a candidate")
	}
}
