package discovery

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDiscoveryExcerptWitnessMigrationRetiresOldClassifiedWindows(t *testing.T) {
	ctx, db := discoveryWindowTestDBAtVersion(t, false)
	user, oldWindow, keptWindow := uuid.New(), uuid.New(), uuid.New()
	for _, migration := range []string{"000035_discovery_classified_window_refs.up.sql"} {
		sql, err := os.ReadFile("../../migrations/" + migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{oldWindow, keptWindow} {
		if _, err := db.Exec(ctx, `INSERT INTO discovery_result_windows
  (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,page_size,item_count,structured_status,semantic_status,
   candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,expires_at)
  VALUES ($1,$2,$3,$3,$4,$5,1,1,'ok','not_requested',false,false,false,false,now()+interval '15 minutes')`,
			id, user, make([]byte, 32), ScoreVersion, AutomaticOrderVersion); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
  (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
   classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id)
  VALUES ($1,0,$3,now(),$4,$5,'checked_classification',$6,$7,$8,$9),
         ($2,0,$10,now(),$4,NULL,'metadata_only',NULL,NULL,NULL,NULL)`,
		oldWindow, keptWindow, uuid.New(), make([]byte, 32), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_cursors VALUES ($1,$2,0)`, make([]byte, 32), oldWindow); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../migrations/000036_discovery_classified_excerpt_witness.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(migration)); err != nil {
		t.Fatal("real 000036 migration failed", err)
	}
	for table, expected := range map[string]int{"discovery_result_windows": 1, "discovery_result_window_items": 1, "discovery_result_window_cursors": 0} {
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != expected {
			t.Fatal("unproved classified window or cursor survived", table, count, err)
		}
	}
	for _, fingerprint := range [][]byte{nil, {1}, make([]byte, 31)} {
		_, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
  (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
   classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,classified_excerpt_fingerprint)
  VALUES ($1,1,$2,now(),$3,$4,'checked_classification',$5,$6,$7,$8,$9)`,
			keptWindow, uuid.New(), make([]byte, 32), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), fingerprint)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatal("missing or partial witness accepted", err)
		}
	}
}
