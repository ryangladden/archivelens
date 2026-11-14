package discovery

import (
	"bytes"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSealedTaxonomyWindowExpiresPhysicallyThroughExistingCleanupCycle(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t) // real 000034–000038, isolated schema
	owner := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, owner); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{8}, 32)
	fingerprint := sha256.Sum256([]byte("test private fingerprint"))
	nonce := bytes.Repeat([]byte{4}, 32)
	now := time.Now().UTC().Truncate(time.Microsecond)
	expired, active := uuid.New(), uuid.New()
	mapping := []taxonomyCursorCriterion{{Kind: ScoreEmotion, Label: "joy", Match: "exact"}}
	for _, item := range []struct {
		window           uuid.UUID
		created, expires time.Time
	}{
		{expired, now.Add(-17 * time.Minute), now.Add(-2 * time.Minute)},
		{active, now, now.Add(14 * time.Minute)},
	} {
		sealed, err := sealTaxonomyCursorMapping(key, taxonomyMappingSealContext{
			owner: owner, windowID: item.window, queryFingerprint: fingerprint,
			scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion, expiresAt: item.expires,
		}, mapping)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO discovery_result_windows
   (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,page_size,item_count,
    structured_status,semantic_status,candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,
    created_at,expires_at,taxonomy_mapping_format,taxonomy_mapping_sealed)
   VALUES ($1,$2,$3,$4,$5,$6,1,2,'ok','not_requested',false,false,false,true,$7,$8,'aes256gcm-v1',$9)`,
			item.window, owner, fingerprint[:], nonce, ScoreVersion, AutomaticOrderVersion, item.created, item.expires, sealed); err != nil {
			t.Fatal(err)
		}
		for ordinal := 0; ordinal < 2; ordinal++ {
			metadata := sha256.Sum256([]byte{byte(ordinal)})
			if _, err = db.Exec(ctx, `INSERT INTO discovery_result_window_items
    (window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,excerpt_status)
    VALUES ($1,$2,$3,now(),$4,'metadata_only')`, item.window, ordinal, uuid.New(), metadata[:]); err != nil {
				t.Fatal(err)
			}
		}
		hash := sha256.Sum256(item.window[:])
		if _, err = db.Exec(ctx, `INSERT INTO discovery_result_window_cursors(token_hash,window_id,consumed) VALUES ($1,$2,1)`, hash[:], item.window); err != nil {
			t.Fatal(err)
		}
	}
	var failures []error
	runWindowCleanupCycle(ctx, PostgresAutomaticWindows{DB: db}, func(err error) { failures = append(failures, err) })
	if len(failures) != 0 {
		t.Fatal("existing purge failed", failures)
	}
	for _, item := range []struct {
		id                                 uuid.UUID
		wantWindows, wantItems, wantHashes int
	}{
		{expired, 0, 0, 0}, {active, 1, 2, 1},
	} {
		var windows, items, hashes int
		for _, check := range []struct {
			query string
			dest  *int
		}{
			{`SELECT count(*) FROM discovery_result_windows WHERE id=$1`, &windows},
			{`SELECT count(*) FROM discovery_result_window_items WHERE window_id=$1`, &items},
			{`SELECT count(*) FROM discovery_result_window_cursors WHERE window_id=$1`, &hashes},
		} {
			if err := db.QueryRow(ctx, check.query, item.id).Scan(check.dest); err != nil {
				t.Fatal(err)
			}
		}
		if windows != item.wantWindows || items != item.wantItems || hashes != item.wantHashes {
			t.Fatal("expired seal or dependent rows survived; or active rows were deleted", item.id, windows, items, hashes)
		}
	}
	var remaining []byte
	if err := db.QueryRow(ctx, `SELECT taxonomy_mapping_sealed FROM discovery_result_windows WHERE id=$1`, active).Scan(&remaining); err != nil || len(remaining) < 29 {
		t.Fatal("unexpired seal lost", err)
	}
}
