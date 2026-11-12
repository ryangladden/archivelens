package discovery

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func privateTestWindowRefs(owner uuid.UUID) automaticWindowReferences {
	revision := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	items := make([]automaticWindowItemRef, 2)
	for i := range items {
		id := uuid.New()
		items[i] = automaticWindowItemRef{documentID: id, documentRevision: revision, metadataDigest: metadataSnapshotDigest(StructuredEvidence{DocumentID: id, Title: "fixture title", DocumentType: "letter"}), excerptStatus: "metadata_only"}
	}
	return automaticWindowReferences{owner: owner, scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion,
		structuredStatus: "ok", semanticStatus: "not_requested", items: items}
}
func privateTestPlan() AutomaticCriteriaPlan {
	return AutomaticCriteriaPlan{Query: "letters mentioning private Bea"}
}

func TestPostgresAutomaticWindowOwnerTicketAndExpiry(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user, other := uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1),($2)`, user, other); err != nil {
		t.Fatal(err)
	}
	refs := privateTestWindowRefs(user)
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	fingerprint, err := fingerprintAutomaticWindow(user, privateTestPlan(), nil, store.FingerprintKey)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := store.Create(ctx, refs, privateTestPlan(), 1)
	if err != nil || len(ticket) != 43 {
		t.Fatal("owner window did not create opaque next-page ticket", err)
	}
	first, err := store.Lookup(ctx, user, ticket)
	if err != nil || first.owner != user || first.consumed != 1 || first.pageSize != 1 || len(first.items) != 2 ||
		first.items[0].metadataDigest != ([32]byte{}) || first.items[0].metadataFingerprint == refs.items[0].metadataDigest ||
		first.items[0].documentID != refs.items[0].documentID || first.items[1].documentID != refs.items[1].documentID ||
		!bytes.Equal(first.queryFingerprint, fingerprint) || first.scoreVersion != ScoreVersion || first.orderVersion != AutomaticOrderVersion {
		t.Fatal("owner did not read bounded ordered references", first, err)
	}
	again, err := store.Lookup(ctx, user, ticket)
	if err != nil || again.consumed != first.consumed || again.items[1] != first.items[1] {
		t.Fatal("repeating a cursor advanced its ordinal", again, err)
	}
	for _, entry := range []struct {
		who   uuid.UUID
		token string
	}{{other, ticket}, {user, "forged"}, {other, "forged"}} {
		hidden, err := store.Lookup(ctx, entry.who, entry.token)
		if !errors.Is(err, ErrAutomaticWindowInvalid) || len(hidden.items) != 0 {
			t.Fatal("foreign/forged ticket leaked a window", hidden, err)
		}
	}
	var saved []byte
	if err = db.QueryRow(ctx, `SELECT token_hash FROM discovery_result_window_cursors WHERE window_id=$1`, first.id).Scan(&saved); err != nil || bytes.Equal(saved, []byte(ticket)) || len(saved) != 32 {
		t.Fatal("raw browser token was persisted", err)
	}
	if _, err = db.Exec(ctx, `UPDATE discovery_result_windows SET created_at=now()-interval '16 minutes',expires_at=now()-interval '1 minute' WHERE id=$1`, first.id); err != nil {
		t.Fatal(err)
	}
	if old, err := store.Lookup(ctx, user, ticket); !errors.Is(err, ErrAutomaticWindowInvalid) || len(old.items) != 0 {
		t.Fatal("expired window was a read grant", old, err)
	}
}

func TestPostgresAutomaticWindowNextTicketIsIdempotentAndOwnerScoped(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user, other := uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1),($2)`, user, other); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	refs := privateTestWindowRefs(user)
	id := uuid.New()
	refs.items = append(refs.items, automaticWindowItemRef{documentID: id, documentRevision: refs.items[0].documentRevision, metadataDigest: metadataSnapshotDigest(StructuredEvidence{DocumentID: id, Title: "fixture title", DocumentType: "letter"}), excerptStatus: "metadata_only"})
	first, err := store.Create(ctx, refs, privateTestPlan(), 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.issueNextTicket(ctx, user, first)
	if err != nil || second == first || len(second) != 43 {
		t.Fatal("next private position was not issued", second, err)
	}
	repeated, err := store.issueNextTicket(ctx, user, first)
	if err != nil || repeated != second {
		t.Fatal("same cursor did not return the same next ticket", repeated, err)
	}
	page, err := store.Lookup(ctx, user, second)
	if err != nil || page.consumed != 2 || len(page.items) != 3 {
		t.Fatal("next ticket changed ordered references", page, err)
	}
	end, err := store.issueNextTicket(ctx, user, second)
	if err != nil || end != "" {
		t.Fatal("bounded end issued another cursor", end, err)
	}
	if foreign, err := store.issueNextTicket(ctx, other, first); !errors.Is(err, ErrAutomaticWindowInvalid) || foreign != "" {
		t.Fatal("another user advanced a private cursor", foreign, err)
	}
	rotated := store
	rotated.FingerprintKey = bytes.Repeat([]byte{8}, 32)
	if rejected, err := rotated.Lookup(ctx, user, first); !errors.Is(err, ErrAutomaticWindowInvalid) || len(rejected.items) != 0 {
		t.Fatal("changed deployment key reopened old cursor references", rejected, err)
	}
	if changed, err := rotated.issueNextTicket(ctx, user, first); !errors.Is(err, ErrAutomaticWindowInvalid) || changed != "" {
		t.Fatal("rotated deployment key silently replaced the previous cursor", changed, err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&count); err != nil || count != 2 {
		t.Fatal("cursor replay created duplicate stored hashes", count, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM discovery_result_window_cursors WHERE consumed=2`); err != nil {
		t.Fatal(err)
	}
	if absent, err := store.issueNextTicket(ctx, user, first); !errors.Is(err, ErrAutomaticWindowInvalid) || absent != "" {
		t.Fatal("legacy private helper minted a missing future hash", absent, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&count); err != nil || count != 1 {
		t.Fatal("missing future cursor was silently recreated", count, err)
	}
}

func TestPostgresAutomaticWindowEvictionAndAccountDeletion(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user, other := uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1),($2)`, user, other); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	oldest := ""
	for i := 0; i < 6; i++ {
		ticket, err := store.Create(ctx, privateTestWindowRefs(user), privateTestPlan(), 1)
		if err != nil {
			t.Fatal("could not create bounded window", err)
		}
		if i == 0 {
			oldest = ticket
		}
		time.Sleep(time.Millisecond) // distinguish creation times under PostgreSQL timestamp precision
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, user).Scan(&count); err != nil || count != 5 {
		t.Fatal("sixth search did not evict the oldest owned window", count, err)
	}
	if lost, err := store.Lookup(ctx, user, oldest); !errors.Is(err, ErrAutomaticWindowInvalid) || len(lost.items) != 0 {
		t.Fatal("evicted cursor survived", lost, err)
	}
	otherTicket, err := store.Create(ctx, privateTestWindowRefs(other), privateTestPlan(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM users WHERE id=$1`, user); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, user).Scan(&count); err != nil || count != 0 {
		t.Fatal("deleted user still owns a window", count, err)
	}
	for _, table := range []string{"discovery_result_window_items", "discovery_result_window_cursors"} {
		if err = db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE window_id NOT IN (SELECT id FROM discovery_result_windows)`).Scan(&count); err != nil || count != 0 {
			t.Fatal("deleted user left orphaned window references", table, count, err)
		}
	}
	if still, err := store.Lookup(ctx, other, otherTicket); err != nil || still.owner != other {
		t.Fatal("evicting/deleting one user harmed another", still, err)
	}
}

func TestPostgresAutomaticWindowConcurrentCreatesKeepFive(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	const workers = 8
	results := make(chan error, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := store.Create(ctx, privateTestWindowRefs(user), privateTestPlan(), 1)
			results <- err
		}()
	}
	group.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal("parallel owner creation failed", err)
		}
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows WHERE user_id=$1`, user).Scan(&count); err != nil || count != 5 {
		t.Fatal("parallel creates bypassed per-owner eviction lock", count, err)
	}
}

func TestPostgresAutomaticWindowPurgeExpiredIsBoundedAndCascades(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	for i := 0; i < 3; i++ {
		if _, err := store.Create(ctx, privateTestWindowRefs(user), privateTestPlan(), 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE discovery_result_windows SET created_at=now()-interval '16 minutes',expires_at=now()-interval '1 minute'
		WHERE id IN (SELECT id FROM discovery_result_windows WHERE user_id=$1 ORDER BY created_at,id LIMIT 2)`, user); err != nil {
		t.Fatal(err)
	}
	if count, err := store.PurgeExpired(ctx, 0); !errors.Is(err, ErrInvalidCandidate) || count != 0 {
		t.Fatal("invalid cleanup limit touched windows", count, err)
	}
	if count, err := store.PurgeExpired(ctx, 501); !errors.Is(err, ErrInvalidCandidate) || count != 0 {
		t.Fatal("unbounded cleanup accepted", count, err)
	}
	removed, err := store.PurgeExpired(ctx, 1)
	if err != nil || removed != 1 {
		t.Fatal("bounded cleanup did not remove exactly one", removed, err)
	}
	removed, err = store.PurgeExpired(ctx, 1)
	if err != nil || removed != 1 {
		t.Fatal("second expired window was not removed", removed, err)
	}
	removed, err = store.PurgeExpired(ctx, 1)
	if err != nil || removed != 0 {
		t.Fatal("unexpired window was removed", removed, err)
	}
	var windows, refs, tickets int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_windows`).Scan(&windows); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_items`).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM discovery_result_window_cursors`).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if windows != 1 || refs != 2 || tickets != 1 {
		t.Fatal("expired cleanup left references or deleted an active window", windows, refs, tickets)
	}
}

func TestPostgresAutomaticWindowRejectsInvalidAndChangedReferences(t *testing.T) {
	ctx, db := discoveryWindowTestDB(t)
	user := uuid.New()
	if _, err := db.Exec(ctx, `INSERT INTO users VALUES ($1)`, user); err != nil {
		t.Fatal(err)
	}
	store := PostgresAutomaticWindows{DB: db, FingerprintKey: bytes.Repeat([]byte{7}, 32)}
	refs := privateTestWindowRefs(user)
	if token, err := store.Create(ctx, refs, AutomaticCriteriaPlan{Query: ""}, 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("unvalidated query entered fingerprint column", err)
	}
	refs.items[1].documentID = refs.items[0].documentID
	if token, err := store.Create(ctx, refs, privateTestPlan(), 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("duplicate ordered ID entered window", err)
	}
	refs = privateTestWindowRefs(user)
	refs.items[0].metadataDigest = [32]byte{}
	if token, err := store.Create(ctx, refs, privateTestPlan(), 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("metadata snapshot absent from candidate", token, err)
	}
	refs = privateTestWindowRefs(user)
	personPlan := privateTestPlan()
	personPlan.People = []AutomaticPersonCriterion{{Role: "author"}}
	if token, err := store.Create(ctx, refs, personPlan, 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("Person-dependent plan was saved as Person-independent", token, err)
	}
	refs.personDependent = true
	if token, err := store.Create(ctx, refs, privateTestPlan(), 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("Person-independent plan was saved as Person-dependent", token, err)
	}
	refs = privateTestWindowRefs(user)
	taxonomyPlan := privateTestPlan()
	taxonomyPlan.Themes = []AutomaticTaxonomyCriterion{{Label: "test"}}
	if token, err := store.Create(ctx, refs, taxonomyPlan, 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("taxonomy-dependent plan was saved as metadata-only", token, err)
	}
	refs.taxonomyDependent = true
	if token, err := store.Create(ctx, refs, privateTestPlan(), 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("metadata-only plan was saved with taxonomy dependency", token, err)
	}
	refs = privateTestWindowRefs(user)
	semanticPlan := privateTestPlan()
	semanticPlan.SemanticQuery = "moving"
	if token, err := store.Create(ctx, refs, semanticPlan, 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("semantic request was stored without its lane/profile", token, err)
	}
	refs.semanticStatus = "ok"
	if token, err := store.Create(ctx, refs, semanticPlan, 1); !errors.Is(err, ErrInvalidCandidate) || token != "" {
		t.Fatal("semantic lane was stored without exact embedding provenance", token, err)
	}
	refs.semanticProvenance = &AutomaticSemanticProvenance{ProviderType: "ollama", Model: "test-model", ModelVersion: "v1",
		ConfigurationVersion: "segment-content-v1", Metric: "cosine", Dimensions: 768,
		QueryVectorSHA256: "fixture-digest"}
	refs.semanticApproximate = true
	semanticTicket, err := store.Create(ctx, refs, semanticPlan, 1)
	if err != nil || semanticTicket == "" {
		t.Fatal("exact semantic profile could not be retained", err)
	}
	semanticWindow, err := store.Lookup(ctx, user, semanticTicket)
	if err != nil || len(semanticWindow.profileFingerprint) != 32 || !semanticWindow.semanticApproximate {
		t.Fatal("semantic ticket lost profile or approximate state", semanticWindow, err)
	}
	refs = privateTestWindowRefs(user)
	token, err := store.Create(ctx, refs, privateTestPlan(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err = db.QueryRow(ctx, `SELECT id FROM discovery_result_windows WHERE user_id=$1 AND semantic_status='not_requested'`, user).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM discovery_result_window_items WHERE window_id=$1 AND ordinal=0`, id); err != nil {
		t.Fatal(err)
	}
	if corrupted, err := store.Lookup(ctx, user, token); !errors.Is(err, ErrAutomaticWindowInvalid) || len(corrupted.items) != 0 {
		t.Fatal("missing ordered reference disclosed another position", corrupted, err)
	}
}
