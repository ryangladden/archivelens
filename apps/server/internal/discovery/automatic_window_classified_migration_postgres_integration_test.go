package discovery

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDiscoveryClassifiedReferenceMigrationRetiresUnprovableOldWindows(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t) // applies committed 000034 in a NEW isolated schema
	user, oldWindow, keptWindow := uuid.New(), uuid.New(), uuid.New()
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
  (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status)
  VALUES ($1,0,$3,now(),$4,$5,'checked_classification'),($2,0,$6,now(),$4,NULL,'metadata_only')`,
		oldWindow, keptWindow, uuid.New(), make([]byte, 32), uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_cursors VALUES ($1,$2,0)`, make([]byte, 32), oldWindow); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../migrations/000035_discovery_classified_window_refs.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, string(migration)); err != nil {
		t.Fatal("real classified migration failed", err)
	}
	var count int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows`).Scan(&count); err != nil || count != 1 {
		t.Fatal("old classified window was not invalidated", count, err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&count); err != nil || count != 0 {
		t.Fatal("old cursor hash survived cascade", count, err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE id=$1`, keptWindow).Scan(&count); err != nil || count != 1 {
		t.Fatal("metadata-only window was removed", count, err)
	}
	invalid := []string{
		`INSERT INTO discovery_result_window_items(window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status)
   VALUES ($1,1,$2,now(),decode(repeat('aa',32),'hex'),$3,'checked_classification')`,
		`INSERT INTO discovery_result_window_items(window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,classified_run_id)
   VALUES ($1,1,$2,now(),decode(repeat('aa',32),'hex'),NULL,'metadata_only',$3)`,
	}
	for _, statement := range invalid {
		_, err := db.Exec(ctx, statement, keptWindow, uuid.New(), uuid.New())
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" {
			t.Fatal("unproved classified source or stale metadata-only source accepted", err)
		}
	}
	run, segRun, first, last := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO discovery_result_window_items
  (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
   classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id)
  VALUES ($1,1,$2,now(),decode(repeat('aa',32),'hex'),$3,'checked_classification',$4,$5,$6,$7)`,
		keptWindow, uuid.New(), uuid.New(), run, segRun, first, last); err != nil {
		t.Fatal("complete non-text classified source rejected", err)
	}
}
