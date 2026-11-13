package discovery

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDiscoveryRankWitnessMigrationRetiresUnprovedClassifiedWindows(t *testing.T) {
	// Start with 000034, then apply the real 000035–000037 SQL in order.
	ctx, db := discoveryWindowTestDBAtVersion(t, false)
	for _, name := range []string{"000035_discovery_classified_window_refs.up.sql", "000036_discovery_classified_excerpt_witness.up.sql"} {
		script, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(script)); err != nil {
			t.Fatal("real ordered migration failed", name, err)
		}
	}
	owner, oldWindow, keptWindow := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, owner); err != nil {
		t.Fatal(err)
	}
	for _, window := range []uuid.UUID{oldWindow, keptWindow} {
		if _, err := db.Exec(ctx, `INSERT INTO discovery_result_windows
 (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,page_size,item_count,structured_status,semantic_status,
 candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,expires_at)
 VALUES ($1,$2,$3,$3,$4,$5,1,1,'ok','not_requested',false,false,false,false,now()+interval '15 minutes')`,
			window, owner, make([]byte, 32), ScoreVersion, AutomaticOrderVersion); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
 (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
 classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,classified_excerpt_fingerprint)
 VALUES ($1,0,$3,now(),$4,$5,'checked_classification',$6,$7,$8,$9,$4),
        ($2,0,$10,now(),$4,NULL,'metadata_only',NULL,NULL,NULL,NULL,NULL)`,
		oldWindow, keptWindow, uuid.New(), make([]byte, 32), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_cursors VALUES ($1,$2,0)`, make([]byte, 32), oldWindow); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../migrations/000037_discovery_classified_rank_witness.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(script)); err != nil {
		t.Fatal("real 000037 migration failed", err)
	}
	for table, want := range map[string]int{"discovery_result_windows": 1, "discovery_result_window_items": 1, "discovery_result_window_cursors": 0} {
		var got int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&got); err != nil || got != want {
			t.Fatal("unproved classified window or cursor survived migration", table, got, err)
		}
	}
	// NULL is deliberately allowed until ranking-time evidence exists. It is
	// NOT a deliverable witness; raw/incomplete bytes and metadata witnesses
	// must not be accepted as evidence by the schema.
	// A well-shaped digest is accepted as storage only; this SQL cannot
	// certify that the bytes were captured at original ranking time.
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
 (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
 classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,
 classified_excerpt_fingerprint,classified_rank_fingerprint)
 VALUES ($1,1,$2,now(),$3,$4,'checked_classification',$5,$6,$7,$8,$3,$3)`,
		keptWindow, uuid.New(), make([]byte, 32), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()); err != nil {
		t.Fatal("valid witness storage shape refused", err)
	}
	for _, sample := range []struct {
		status string
		value  []byte
	}{
		{"metadata_only", make([]byte, 32)},
		{"checked_classification", []byte{1}},
		{"checked_classification", make([]byte, 33)},
	} {
		var best, run, segmentation, first, last any
		var excerpt any
		if sample.status == "checked_classification" {
			best, run, segmentation, first, last = uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
			excerpt = make([]byte, 32)
		}
		_, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
 (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
 classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,
 classified_excerpt_fingerprint,classified_rank_fingerprint)
 VALUES ($1,2,$2,now(),$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			keptWindow, uuid.New(), make([]byte, 32), best, sample.status,
			run, segmentation, first, last, excerpt, sample.value)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != "discovery_result_window_classified_rank_check" {
			t.Fatal("invalid rank witness accepted", sample.status, err)
		}
	}
}
