package jobs

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSecondaryScoreMigrationRepairsOnlyProvableLegacyCoverage(t *testing.T) {
	url := testingDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("test database configuration invalid")
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer pool.Close()
	for _, statement := range []string{
		`CREATE TEMP TABLE classification_runs (id uuid PRIMARY KEY, expected_segment_count integer NOT NULL, taxonomy_manifest jsonb NOT NULL)`,
		`CREATE TEMP TABLE segment_classifications (classification_run_id uuid NOT NULL, segment_id uuid NOT NULL, secondary_emotion text NOT NULL, base_scores jsonb NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal("isolated legacy migration fixture unavailable")
		}
	}

	completeRunID, incompleteRunID := uuid.New(), uuid.New()
	completeManifest := json.RawMessage(`{"version":1,"hash":"legacy:test","emotions":{"joy":"legacy","sadness":"legacy","happy":"legacy","neutral":"legacy"},"themes":{"family_life":"legacy"},"complete":{"emotions":{"joy":"legacy","sadness":"legacy","happy":"legacy","neutral":"legacy"},"themes":{"family_life":"legacy"}}}`)
	incompleteManifest := json.RawMessage(`{"version":1,"hash":"legacy:test","emotions":{"joy":"legacy","happy":"legacy"},"themes":{"family_life":"legacy"},"complete":{"emotions":{"joy":"legacy","happy":"legacy"},"themes":{"family_life":"legacy"}}}`)
	for _, row := range []struct {
		id       uuid.UUID
		count    int
		manifest json.RawMessage
	}{{completeRunID, 2, completeManifest}, {incompleteRunID, 2, incompleteManifest}} {
		if _, err := pool.Exec(ctx, `INSERT INTO classification_runs(id,expected_segment_count,taxonomy_manifest) VALUES ($1,$2,$3)`, row.id, row.count, row.manifest); err != nil {
			t.Fatal("legacy migration run fixture insert failed")
		}
	}
	for _, row := range []struct {
		runID      uuid.UUID
		segmentID  uuid.UUID
		secondary  string
		baseScores string
	}{
		{completeRunID, uuid.New(), "happy", `{"joy":0.8,"sadness":0.1}`},
		{completeRunID, uuid.New(), "happy", `{"joy":0.7}`},
		{incompleteRunID, uuid.New(), "happy", `{"joy":0.9}`},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO segment_classifications(classification_run_id,segment_id,secondary_emotion,base_scores) VALUES ($1,$2,$3,$4)`, row.runID, row.segmentID, row.secondary, row.baseScores); err != nil {
			t.Fatal("legacy migration segment fixture insert failed")
		}
	}
	migration, err := os.ReadFile("../../migrations/000041_secondary_classification_scores.up.sql")
	if err != nil {
		t.Fatal("secondary-score migration unavailable")
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal("secondary-score migration failed on isolated legacy fixtures")
	}

	for _, tc := range []struct {
		id       uuid.UUID
		complete []string
	}{
		{completeRunID, []string{"joy"}},
		{incompleteRunID, []string{}},
	} {
		var manifestJSON []byte
		if err := pool.QueryRow(ctx, `SELECT taxonomy_manifest FROM classification_runs WHERE id=$1`, tc.id).Scan(&manifestJSON); err != nil {
			t.Fatal("repaired legacy manifest could not be read")
		}
		var manifest TaxonomyManifest
		if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
			t.Fatal("repaired legacy manifest was invalid")
		}
		if len(manifest.Complete["emotions"]) != len(tc.complete) {
			t.Fatalf("unexpected repaired emotion coverage for run %s: %#v", tc.id, manifest.Complete["emotions"])
		}
		for _, label := range tc.complete {
			if _, ok := manifest.Complete["emotions"][label]; !ok {
				t.Fatalf("persisted full-score key %q was not retained", label)
			}
		}
		if _, ok := manifest.Emotions["happy"]; !ok {
			t.Fatal("migration changed historical catalog provenance")
		}
		if manifest.Complete["themes"]["family_life"] != "legacy" {
			t.Fatal("migration changed unrelated theme coverage")
		}
	}
	var nullScores, unchangedWinners int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE secondary_scores IS NULL),count(*) FILTER (WHERE secondary_emotion='happy') FROM segment_classifications`).Scan(&nullScores, &unchangedWinners); err != nil || nullScores != 3 || unchangedWinners != 3 {
		t.Fatalf("migration fabricated candidate scores or changed selected labels: null=%d winners=%d err=%v", nullScores, unchangedWinners, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO segment_classifications(classification_run_id,segment_id,secondary_emotion,base_scores,secondary_scores) VALUES ($1,$2,'neutral','{}'::jsonb,'{}'::jsonb)`, incompleteRunID, uuid.New()); err != nil {
		t.Fatal("empty persisted candidate map was rejected")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO segment_classifications(classification_run_id,segment_id,secondary_emotion,base_scores,secondary_scores) VALUES ($1,$2,'neutral','{}'::jsonb,'[]'::jsonb)`, incompleteRunID, uuid.New()); err == nil {
		t.Fatal("non-object candidate score map passed the database constraint")
	}
	oversizedSegmentID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO segment_classifications(classification_run_id,segment_id,secondary_emotion,base_scores,secondary_scores) VALUES ($1,$2,'neutral','{}'::jsonb,'{}'::jsonb)`, incompleteRunID, oversizedSegmentID); err != nil {
		t.Fatal("bounded score constraint fixture insert failed")
	}
	if _, err := pool.Exec(ctx, `UPDATE segment_classifications SET secondary_scores=jsonb_build_object('oversized',repeat('x',17000)) WHERE segment_id=$1`, oversizedSegmentID); err == nil {
		t.Fatal("oversized candidate score payload passed the database constraint")
	}

	down, err := os.ReadFile("../../migrations/000041_secondary_classification_scores.down.sql")
	if err != nil {
		t.Fatal("secondary-score rollback migration unavailable")
	}
	if _, err := pool.Exec(ctx, string(down)); err != nil {
		t.Fatal("secondary-score rollback failed on isolated legacy fixture")
	}
	var columnRemains bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('pg_temp.segment_classifications') AND attname='secondary_scores' AND NOT attisdropped)`).Scan(&columnRemains); err != nil || columnRemains {
		t.Fatalf("rollback left the secondary score column: remains=%v err=%v", columnRemains, err)
	}
}
