package discovery

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestTaxonomyMappingMigrationRetainsOldWindowsAndBoundsOptionalSeal(t *testing.T) {
	ctx, db := discoveryWindowTestDBAtVersion(t, false) // real 000034, then real ordered SQL
	owner, oldWindow, classified := uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, owner); err != nil {
		t.Fatal(err)
	}
	insert := func(id uuid.UUID, taxonomy bool) {
		t.Helper()
		if _, err := db.Exec(ctx, `INSERT INTO discovery_result_windows
 (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,page_size,item_count,structured_status,semantic_status,
 candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,1,1,'ok','not_requested',false,false,false,$7,now()+interval '15 minutes')`,
			id, owner, bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32), ScoreVersion, AutomaticOrderVersion, taxonomy); err != nil {
			t.Fatal(err)
		}
	}
	insert(oldWindow, false)
	for _, name := range []string{"000035_discovery_classified_window_refs.up.sql", "000036_discovery_classified_excerpt_witness.up.sql",
		"000037_discovery_classified_rank_witness.up.sql", "000038_discovery_taxonomy_mapping_seal.up.sql"} {
		script, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(script)); err != nil {
			t.Fatal("ordered migration failed", name, err)
		}
	}
	var format *string
	var payload []byte
	if err := db.QueryRow(ctx, `SELECT taxonomy_mapping_format,taxonomy_mapping_sealed FROM discovery_result_windows WHERE id=$1`, oldWindow).Scan(&format, &payload); err != nil || format != nil || payload != nil {
		t.Fatal("old window migrated into forged continuation evidence", err)
	}
	insert(classified, true)
	for _, sample := range []struct {
		label, format string
		size          int
		taxonomy      bool
	}{
		{"missing payload", "aes256gcm-v1", 0, true},
		{"missing format", "", 29, true},
		{"unknown format", "future-v2", 29, true},
		{"short payload", "aes256gcm-v1", 28, true},
		{"oversize payload", "aes256gcm-v1", 4125, true},
		{"wrong shape", "aes256gcm-v1", 29, false},
	} {
		target := classified
		if !sample.taxonomy {
			target = oldWindow
		}
		var version any = sample.format
		if sample.format == "" {
			version = nil
		}
		var encrypted any = bytes.Repeat([]byte{3}, sample.size)
		if sample.size == 0 {
			encrypted = nil
		}
		_, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format=$2,taxonomy_mapping_sealed=$3 WHERE id=$1`, target, version, encrypted)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != "discovery_result_window_taxonomy_mapping_check" {
			t.Fatal("schema accepted invalid mapping", sample.label, err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format='aes256gcm-v1',taxonomy_mapping_sealed=$2 WHERE id=$1`,
		classified, bytes.Repeat([]byte{4}, 29)); err != nil {
		t.Fatal("valid sealed storage shape rejected", err)
	}
	// SQL length/shape checks cannot authenticate bytes; the private codec and
	// future ticket reader must reject this synthetic, otherwise-valid shape.
	down, err := os.ReadFile("../../migrations/000038_discovery_taxonomy_mapping_seal.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(down)); err != nil {
		t.Fatal("ordered down migration failed", err)
	}
	var surviving int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE id=$1`, oldWindow).Scan(&surviving); err != nil || surviving != 1 {
		t.Fatal("old unsealed window lost on rollback", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE id=$1`, classified).Scan(&surviving); err != nil || surviving != 0 {
		t.Fatal("sealed window survived loss of its mapping", err)
	}
}
