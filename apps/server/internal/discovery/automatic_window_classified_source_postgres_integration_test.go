package discovery

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// This verifies reference SHAPE, not that arbitrary UUIDs point to current
// classification rows. Only a future same-snapshot evidence check can do that.
func TestPostgresAutomaticWindowPersistsWellFormedClassifiedIdentifiers(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	refs := privateTestWindowRefs(user)
	source := classifiedSourceReference{classificationRunID: uuid.New(), segmentationRunID: uuid.New(), firstSpanID: uuid.New(), lastSpanID: uuid.New()}
	refs.items[0].bestSegmentID = uuid.New()
	refs.items[0].excerptStatus = "checked_classification"
	refs.items[0].classifiedSource = source
	witness, err := excerptWitness(StructuredPassageText{DocumentID: refs.items[0].documentID, SegmentID: refs.items[0].bestSegmentID,
		Snippet: "private test excerpt", contentDigest: sha256.Sum256([]byte("private test excerpt")), Pages: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	refs.items[0].classifiedWitness = witness
	refs.taxonomyDependent = true
	plan := privateTestPlan()
	plan.Themes = []AutomaticTaxonomyCriterion{{Label: "test"}}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32), MappingKey: bytes.Repeat([]byte{11}, 32)}
	missing := refs
	missing.items = append([]automaticWindowItemRef(nil), refs.items...)
	for _, invalid := range []classifiedSourceReference{
		{},
		{classificationRunID: source.classificationRunID, segmentationRunID: source.segmentationRunID, firstSpanID: source.firstSpanID},
	} {
		missing.items[0].classifiedSource = invalid
		if ticket, err := store.Create(ctx, missing, plan, 1); !errors.Is(err, ErrInvalidCandidate) || ticket != "" {
			t.Fatal("classified candidate stored without a complete reference shape", ticket, err)
		}
	}
	missing.items[0] = refs.items[0]
	missing.items[0].classifiedWitness = classifiedExcerptWitness{}
	if ticket, err := store.Create(ctx, missing, plan, 1); !errors.Is(err, ErrInvalidCandidate) || ticket != "" {
		t.Fatal("classified candidate stored without full content/citation witness", ticket, err)
	}
	forged := refs
	forged.items = append([]automaticWindowItemRef(nil), refs.items...)
	forged.items[1].classifiedSource = source
	if ticket, err := store.Create(ctx, forged, plan, 1); !errors.Is(err, ErrInvalidCandidate) || ticket != "" {
		t.Fatal("metadata-only candidate borrowed classified source", ticket, err)
	}
	// The identifiers are deliberately synthetic: successful storage must not
	// be mistaken for proof of a current run, taxonomy, or passage.
	ticket, err := store.Create(ctx, refs, plan, 1)
	if err != nil || len(ticket) != 43 {
		t.Fatal("complete classified revision references not saved", err)
	}
	window, err := store.Lookup(ctx, user, ticket)
	if err != nil || len(window.items) != 2 || window.items[0].classifiedSource != source || window.items[0].classifiedFingerprint == ([32]byte{}) ||
		window.items[1].classifiedSource != (classifiedSourceReference{}) || window.items[1].classifiedFingerprint != ([32]byte{}) || window.items[0].bestSegmentID != refs.items[0].bestSegmentID {
		t.Fatal("stored classified source changed selected document, segment or run", window, err)
	}
	var storedFormat *string
	var storedSeal, storedRank []byte
	if err := db.QueryRow(ctx, `SELECT w.taxonomy_mapping_format,w.taxonomy_mapping_sealed,i.classified_rank_fingerprint FROM discovery_result_windows w JOIN discovery_result_window_items i ON i.window_id=w.id WHERE w.id=$1 AND i.ordinal=0`, window.id).
		Scan(&storedFormat, &storedSeal, &storedRank); err != nil || storedFormat != nil || storedSeal != nil || storedRank != nil {
		t.Fatal("shape-only classified window acquired taxonomy continuation evidence", err)
	}
	var planFingerprint [32]byte
	copy(planFingerprint[:], window.queryFingerprint)
	sealContext := taxonomyMappingSealContext{owner: user, windowID: window.id,
		queryFingerprint: planFingerprint, scoreVersion: window.scoreVersion, orderVersion: window.orderVersion, expiresAt: window.expiresAt}
	if got, openErr := openTaxonomyCursorMapping(store.MappingKey, sealContext, time.Now(), storedSeal); !errors.Is(openErr, ErrAutomaticWindowInvalid) || len(got) != 0 {
		t.Fatal("generic reference opened absent taxonomy mapping", openErr)
	}
	// Even a syntactically valid authenticated seal on a shape-only window
	// cannot replace the missing original rank witness or metadata-only item.
	forgedSeal, err := sealTaxonomyCursorMapping(store.MappingKey, sealContext, []taxonomyCursorCriterion{{Kind: ScoreEmotion, Label: "joy", Match: "exact"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format='aes256gcm-v1',taxonomy_mapping_sealed=$2 WHERE id=$1`, window.id, forgedSeal); err != nil {
		t.Fatal(err)
	}
	if leaked, readErr := store.readCurrentTaxonomyPage(ctx, user, ticket); !errors.Is(readErr, ErrAutomaticWindowInvalid) || len(leaked.metadata) != 0 {
		t.Fatal("fabricated mapping granted a shape-only taxonomy page", readErr)
	}
	var run, segRun, first, last *uuid.UUID
	var stored []byte
	err = db.QueryRow(ctx, `SELECT classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,classified_excerpt_fingerprint
  FROM discovery_result_window_items WHERE window_id=$1 AND ordinal=0`, window.id).Scan(&run, &segRun, &first, &last, &stored)
	fingerprint, fingerprintErr := keyedClassifiedExcerptFingerprint(store.FingerprintKey, user, window.id, 0, refs.items[0], witness)
	if err != nil || fingerprintErr != nil || !bytes.Equal(stored, fingerprint[:]) || bytes.Equal(stored, witness.contentDigest[:]) || bytes.Equal(stored, witness.pagesDigest[:]) ||
		run == nil || *run != source.classificationRunID || segRun == nil || *segRun != source.segmentationRunID || first == nil || *first != source.firstSpanID || last == nil || *last != source.lastSpanID {
		t.Fatal("database stored different source revisions", err)
	}
	// The old metadata-only reader must still refuse passage-backed windows.
	if exposed, err := store.readCurrentMetadataPage(ctx, user, ticket); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(exposed.slice.refs) != 0 || len(exposed.slice.metadata) != 0 || exposed.nextTicket != "" {
		t.Fatal("new revision IDs were mistaken for authorized excerpt delivery", exposed, err)
	}
}
