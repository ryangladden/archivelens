package discovery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// Generic for missing, forged, expired and another user's ticket. Never use
// a distinct public error to confirm another user's window exists.
var ErrAutomaticWindowInvalid = errors.New("invalid Discovery result window")

type PostgresAutomaticWindows struct {
	DB             *pgxpool.Pool
	FingerprintKey []byte // injected deployment secret; never logged or persisted
	MappingKey     []byte // separate 32-byte AES-256-GCM key; private taxonomy creation only
}

type automaticStoredWindow struct {
	id                                    uuid.UUID // server-only, never a browser token
	owner                                 uuid.UUID
	consumed                              int
	pageSize                              int
	queryFingerprint                      []byte // keyed digest from an eventual validated query; no raw query stored
	scoreVersion, orderVersion            string
	candidateLimited, semanticApproximate bool
	personDependent                       bool
	taxonomyDependent                     bool
	structuredStatus, semanticStatus      string
	profileFingerprint                    []byte
	cursorNonce                           []byte // random per-window input, not a browser ticket
	expiresAt                             time.Time
	items                                 []automaticWindowItemRef // only ordered IDs, selected segment and evidence kind
}

func automaticProfileFingerprint(p *AutomaticSemanticProvenance) ([]byte, error) {
	if p == nil {
		return nil, nil
	}
	if p.ProviderType == "" || p.Model == "" || p.ModelVersion == "" || p.QueryVectorSHA256 == "" {
		return nil, ErrInvalidCandidate
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return nil, ErrInvalidCandidate
	}
	sum := sha256.Sum256(encoded)
	return sum[:], nil
}

// Create is INTERNAL: it persists a bounded, owned reference window and a
// one-use-position (not single-use) random ticket for the next consumed page.
// This is not a response grant. Classification IDs are shape-checked here,
// not proven to exist, remain current or support the earlier rank. A future
// classified page reader must verify that evidence in its authorization
// snapshot against a separately saved, privacy-reviewed witness. The query
// fingerprint is derived internally with a deployment secret; no raw query
// text is saved.
// No HTTP endpoint calls this store until an atomic current-evidence page
// reader and cursor failure contract have been tested.
func (s PostgresAutomaticWindows) Create(ctx context.Context, refs automaticWindowReferences, plan AutomaticCriteriaPlan, pageSize int) (string, error) {
	return s.create(ctx, refs, plan, pageSize, nil)
}

// checkBeforeCommit runs after inserts but before the transaction commits.
// It must not disclose references until commit succeeds. Existing internal
// callers of Create do not acquire any additional authorization from this.
func (s PostgresAutomaticWindows) create(ctx context.Context, refs automaticWindowReferences, plan AutomaticCriteriaPlan, pageSize int,
	checkBeforeCommit func(context.Context, pgx.Tx) error) (string, error) {
	if s.DB == nil || refs.owner == uuid.Nil || pageSize < 1 || pageSize > MaxResultPageSize ||
		len(refs.items) == 0 || len(refs.items) > MaxStructuredDocuments || refs.scoreVersion != ScoreVersion || refs.orderVersion != AutomaticOrderVersion ||
		(refs.semanticStatus == "ok") != (refs.semanticProvenance != nil) ||
		(plan.SemanticQuery != "") != (refs.semanticStatus != "not_requested") ||
		refs.personDependent != (len(plan.People) > 0) ||
		refs.taxonomyDependent != (len(plan.Emotions)+len(plan.Themes) > 0) ||
		!validAutomaticDocumentStatus(refs.structuredStatus, "ok", "partial", "failed", "not_requested") ||
		!validAutomaticDocumentStatus(refs.semanticStatus, "ok", "failed", "not_requested") {
		return "", ErrInvalidCandidate
	}
	queryFingerprint, err := fingerprintAutomaticWindow(refs.owner, plan, refs.semanticProvenance, s.FingerprintKey)
	if err != nil {
		return "", err
	}
	profile, err := automaticProfileFingerprint(refs.semanticProvenance)
	if err != nil {
		return "", err
	}
	seen := map[uuid.UUID]bool{}
	for _, ref := range refs.items {
		if ref.documentID == uuid.Nil || ref.documentRevision.IsZero() || ref.metadataDigest == ([32]byte{}) || seen[ref.documentID] ||
			(ref.excerptStatus == "metadata_only") != (ref.bestSegmentID == uuid.Nil) ||
			(ref.excerptStatus == "checked_classification") != ref.classifiedSource.complete() ||
			(ref.excerptStatus == "checked_classification") != (ref.classifiedWitness.contentDigest != ([32]byte{}) && ref.classifiedWitness.pagesDigest != ([32]byte{})) ||
			(ref.excerptStatus != "checked_classification" && (ref.classifiedSource != (classifiedSourceReference{}) || ref.classifiedWitness != (classifiedExcerptWitness{}))) ||
			!validAutomaticDocumentStatus(ref.excerptStatus, "metadata_only", "checked_classification", "checked_ann", "ann_excerpt_unavailable") {
			return "", ErrInvalidCandidate
		}
		seen[ref.documentID] = true
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return "", diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	ticket, err := s.insertWindowTx(ctx, tx, refs, pageSize, queryFingerprint, profile, nil, nil, checkBeforeCommit)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", diagnostics.At(err)
	}
	return ticket, nil
}

// insertWindowTx never commits. Only the checked original-ranking caller may
// supply rank fingerprints captured earlier in THIS transaction; Create and
// older shape-only helpers always pass nil and persist no rank proof.
func (s PostgresAutomaticWindows) insertWindowTx(ctx context.Context, tx pgx.Tx, refs automaticWindowReferences, pageSize int,
	queryFingerprint, profile []byte, ranked [][32]byte, mapping []taxonomyCursorCriterion, checkBeforeCommit func(context.Context, pgx.Tx) error) (string, error) {
	if (ranked == nil) != (mapping == nil) || ranked != nil && len(ranked) != len(refs.items) {
		return "", ErrInvalidCandidate
	}
	// Serialize eviction with every other create for the same account, not an
	// in-memory mutex tied to one API process. Missing owners cannot create rows.
	var err error
	var owner uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, refs.owner).Scan(&owner); errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAutomaticWindowInvalid
	} else if err != nil {
		return "", diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM discovery_result_windows WHERE user_id=$1 AND expires_at<=now()`, owner); err != nil {
		return "", diagnostics.At(err)
	}
	// Keep only four newest windows before inserting the fifth; CASCADE removes
	// evicted items and cursor hashes. Same-time ties are deterministic.
	if _, err = tx.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id IN (
  SELECT id FROM discovery_result_windows WHERE user_id=$1
  ORDER BY created_at DESC,id DESC OFFSET 4)`, owner); err != nil {
		return "", diagnostics.At(err)
	}
	windowID := uuid.New()
	nonce := make([]byte, 32)
	if _, err = rand.Read(nonce); err != nil {
		return "", diagnostics.At(err)
	}
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `INSERT INTO discovery_result_windows
  (id,user_id,query_fingerprint,cursor_nonce,score_version,order_version,profile_fingerprint,page_size,item_count,
   structured_status,semantic_status,candidate_limited,semantic_approximate,person_dependent,taxonomy_dependent,expires_at)
  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,now()+interval '15 minutes') RETURNING expires_at`,
		windowID, owner, queryFingerprint, nonce, refs.scoreVersion, refs.orderVersion, profile, pageSize, len(refs.items),
		refs.structuredStatus, refs.semanticStatus, refs.candidateLimited, refs.semanticApproximate, refs.personDependent, refs.taxonomyDependent).Scan(&expiresAt)
	if err != nil {
		return "", diagnostics.At(err)
	}
	if mapping != nil {
		if len(queryFingerprint) != 32 {
			return "", ErrInvalidCandidate
		}
		var planFingerprint [32]byte
		copy(planFingerprint[:], queryFingerprint)
		sealed, sealErr := sealTaxonomyCursorMapping(s.MappingKey, taxonomyMappingSealContext{
			owner: owner, windowID: windowID, queryFingerprint: planFingerprint,
			scoreVersion: refs.scoreVersion, orderVersion: refs.orderVersion, expiresAt: expiresAt,
		}, mapping)
		if sealErr != nil {
			return "", sealErr
		}
		if _, err = tx.Exec(ctx, `UPDATE discovery_result_windows SET taxonomy_mapping_format='aes256gcm-v1',taxonomy_mapping_sealed=$2 WHERE id=$1 AND user_id=$3`,
			windowID, sealed, owner); err != nil {
			return "", diagnostics.At(err)
		}
	}
	for ordinal, ref := range refs.items {
		fingerprint, fingerprintErr := keyedMetadataFingerprint(s.FingerprintKey, ref.metadataDigest)
		if fingerprintErr != nil {
			return "", fingerprintErr
		}
		var segment any
		if ref.bestSegmentID != uuid.Nil {
			segment = ref.bestSegmentID
		}
		var classRun, segRun, firstSpan, lastSpan, classFingerprint, rankFingerprint any
		if ranked != nil {
			if ref.excerptStatus != "checked_classification" || ranked[ordinal] == ([32]byte{}) {
				return "", ErrInvalidCandidate
			}
			rankFingerprint = ranked[ordinal][:]
		}
		if ref.excerptStatus == "checked_classification" {
			classRun, segRun = ref.classifiedSource.classificationRunID, ref.classifiedSource.segmentationRunID
			firstSpan, lastSpan = ref.classifiedSource.firstSpanID, ref.classifiedSource.lastSpanID
			verified, fpErr := keyedClassifiedExcerptFingerprint(s.FingerprintKey, owner, windowID, ordinal, ref, ref.classifiedWitness)
			if fpErr != nil {
				return "", fpErr
			}
			classFingerprint = verified[:]
		}
		if _, err = tx.Exec(ctx, `INSERT INTO discovery_result_window_items(window_id,ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
   classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,classified_excerpt_fingerprint,classified_rank_fingerprint)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, windowID, ordinal, ref.documentID, ref.documentRevision, fingerprint[:], segment, ref.excerptStatus,
			classRun, segRun, firstSpan, lastSpan, classFingerprint, rankFingerprint); err != nil {
			return "", diagnostics.At(err)
		}
	}
	ticket := ""
	// Every bounded ordinal is immutable at creation. Persist only HMAC-derived
	// token hashes (at most 199), so concurrent checked reads need no cursor
	// write and can safely repeat the same position in one read snapshot.
	for consumed := pageSize; consumed < len(refs.items); consumed += pageSize {
		issued, deriveErr := deriveAutomaticWindowTicket(s.FingerprintKey, nonce, owner, windowID, consumed, pageSize, expiresAt,
			queryFingerprint, profile, refs.scoreVersion, refs.orderVersion)
		if deriveErr != nil {
			return "", deriveErr
		}
		if consumed == pageSize {
			ticket = issued
		}
		secret, _ := base64.RawURLEncoding.DecodeString(issued)
		hash := sha256.Sum256(secret)
		if _, err = tx.Exec(ctx, `INSERT INTO discovery_result_window_cursors(token_hash,window_id,consumed)
   VALUES ($1,$2,$3)`, hash[:], windowID, consumed); err != nil {
			return "", diagnostics.At(err)
		}
	}
	if checkBeforeCommit != nil {
		if err = checkBeforeCommit(ctx, tx); err != nil {
			return "", err
		}
	}
	return ticket, nil
}

// issueNextTicket is an older internal position lookup. It NEVER inserts a
// token hash and does NOT authorize any document or ranking evidence; only
// readCurrentMetadataPage checks a cursor page in one read snapshot. Never
// call this helper from an HTTP result handler.
func (s PostgresAutomaticWindows) issueNextTicket(ctx context.Context, user uuid.UUID, ticket string) (string, error) {
	window, err := s.Lookup(ctx, user, ticket)
	if err != nil {
		return "", err
	}
	next := window.consumed + window.pageSize
	if next >= len(window.items) {
		return "", nil // end of bounded window, NOT proof of archive completeness
	}
	issued, err := deriveAutomaticWindowTicket(s.FingerprintKey, window.cursorNonce, user, window.id, next, window.pageSize,
		window.expiresAt, window.queryFingerprint, window.profileFingerprint, window.scoreVersion, window.orderVersion)
	if err != nil {
		return "", err
	}
	secret, _ := base64.RawURLEncoding.DecodeString(issued)
	hash := sha256.Sum256(secret)
	var saved []byte
	err = s.DB.QueryRow(ctx, `SELECT c.token_hash FROM discovery_result_window_cursors c
		JOIN discovery_result_windows w ON w.id=c.window_id
		WHERE w.id=$1 AND w.user_id=$2 AND w.expires_at>now() AND c.consumed=$3`, window.id, user, next).Scan(&saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAutomaticWindowInvalid
	}
	if err != nil {
		return "", diagnostics.At(err)
	}
	if len(saved) != 32 || subtle.ConstantTimeCompare(saved, hash[:]) != 1 {
		return "", ErrAutomaticWindowInvalid
	}
	return issued, nil
}

// PurgeExpired deletes a bounded number of expired owner windows and cascades
// their references/ticket hashes. The optional API maintenance loop calls it;
// no HTTP endpoint invokes it and expiry already prevents ticket lookups.
func (s PostgresAutomaticWindows) PurgeExpired(ctx context.Context, limit int) (int64, error) {
	if s.DB == nil || limit < 1 || limit > 500 {
		return 0, ErrInvalidCandidate
	}
	result, err := s.DB.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id IN (
		SELECT id FROM discovery_result_windows WHERE expires_at<=now()
		ORDER BY expires_at,id LIMIT $1)`, limit)
	if err != nil {
		return 0, diagnostics.At(err)
	}
	return result.RowsAffected(), nil
}

// Lookup returns references only. Authorization of every document, Person,
// revision, excerpt and page still MUST happen in one consistent transaction
// at actual delivery; this method alone must never build a browser result.
func (s PostgresAutomaticWindows) Lookup(ctx context.Context, user uuid.UUID, ticket string) (automaticStoredWindow, error) {
	if s.DB == nil {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return automaticStoredWindow{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	window, err := s.lookupWindowTx(ctx, tx, user, ticket)
	if err != nil {
		return automaticStoredWindow{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return automaticStoredWindow{}, diagnostics.At(err)
	}
	return window, nil
}

// lookupWindowTx shares the SAME snapshot as a subsequent current-evidence
// read. It only checks the ticket/owner and reference integrity; not access to
// any document, Person, classification, snippet or page.
func (s PostgresAutomaticWindows) lookupWindowTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, ticket string) (automaticStoredWindow, error) {
	if tx == nil || user == uuid.Nil || len(ticket) != 43 {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	secret, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil || len(secret) != 32 {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	hash := sha256.Sum256(secret)
	window := automaticStoredWindow{owner: user, items: []automaticWindowItemRef{}}
	var count int
	err = tx.QueryRow(ctx, `SELECT w.id,c.consumed,w.page_size,w.item_count,w.query_fingerprint,w.cursor_nonce,w.expires_at,w.score_version,w.order_version,
  w.profile_fingerprint,w.structured_status,w.semantic_status,w.candidate_limited,w.semantic_approximate,w.person_dependent,w.taxonomy_dependent
  FROM discovery_result_window_cursors c JOIN discovery_result_windows w ON w.id=c.window_id
  WHERE c.token_hash=$1 AND w.user_id=$2 AND w.expires_at>now()`, hash[:], user).
		Scan(&window.id, &window.consumed, &window.pageSize, &count, &window.queryFingerprint, &window.cursorNonce, &window.expiresAt, &window.scoreVersion,
			&window.orderVersion, &window.profileFingerprint, &window.structuredStatus, &window.semanticStatus,
			&window.candidateLimited, &window.semanticApproximate, &window.personDependent, &window.taxonomyDependent)
	if errors.Is(err, pgx.ErrNoRows) {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	if err != nil {
		return automaticStoredWindow{}, diagnostics.At(err)
	}
	if count < 0 || count > MaxStructuredDocuments || window.consumed < 0 || window.consumed > count ||
		window.pageSize < 1 || window.pageSize > MaxResultPageSize || window.scoreVersion != ScoreVersion || window.orderVersion != AutomaticOrderVersion ||
		len(window.queryFingerprint) != 32 || len(window.cursorNonce) != 32 || (window.semanticStatus == "ok") != (len(window.profileFingerprint) == 32) {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	expectedTicket, err := deriveAutomaticWindowTicket(s.FingerprintKey, window.cursorNonce, user, window.id, window.consumed,
		window.pageSize, window.expiresAt, window.queryFingerprint, window.profileFingerprint, window.scoreVersion, window.orderVersion)
	if err != nil {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	expectedSecret, _ := base64.RawURLEncoding.DecodeString(expectedTicket)
	if subtle.ConstantTimeCompare(secret, expectedSecret) != 1 {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	rows, err := tx.Query(ctx, `SELECT ordinal,document_id,document_updated_at,metadata_fingerprint,best_segment_id,excerpt_status,
  classified_run_id,classified_segmentation_run_id,classified_first_span_id,classified_last_span_id,classified_excerpt_fingerprint,classified_rank_fingerprint FROM discovery_result_window_items
  WHERE window_id=$1 ORDER BY ordinal`, window.id)
	if err != nil {
		return automaticStoredWindow{}, diagnostics.At(err)
	}
	for rows.Next() {
		var ordinal int
		var ref automaticWindowItemRef
		var segment *uuid.UUID
		var fingerprint []byte
		var classRun, segRun, firstSpan, lastSpan *uuid.UUID
		var classFingerprint, rankFingerprint []byte
		if err = rows.Scan(&ordinal, &ref.documentID, &ref.documentRevision, &fingerprint, &segment, &ref.excerptStatus,
			&classRun, &segRun, &firstSpan, &lastSpan, &classFingerprint, &rankFingerprint); err != nil {
			break
		}
		if ordinal != len(window.items) || ref.documentID == uuid.Nil || ref.documentRevision.IsZero() || len(fingerprint) != 32 {
			err = ErrAutomaticWindowInvalid
			break
		}
		copy(ref.metadataFingerprint[:], fingerprint)
		if classRun != nil && segRun != nil && firstSpan != nil && lastSpan != nil {
			ref.classifiedSource = classifiedSourceReference{classificationRunID: *classRun, segmentationRunID: *segRun,
				firstSpanID: *firstSpan, lastSpanID: *lastSpan}
		}
		if (ref.excerptStatus == "checked_classification") != ref.classifiedSource.complete() ||
			(ref.excerptStatus == "checked_classification") != (len(classFingerprint) == 32) ||
			(ref.excerptStatus != "checked_classification" && (classRun != nil || segRun != nil || firstSpan != nil || lastSpan != nil)) ||
			(ref.excerptStatus == "checked_classification" && (classRun == nil || segRun == nil || firstSpan == nil || lastSpan == nil)) {
			err = ErrAutomaticWindowInvalid
			break
		}
		if len(rankFingerprint) != 0 && (len(rankFingerprint) != 32 || ref.excerptStatus != "checked_classification") {
			err = ErrAutomaticWindowInvalid
			break
		}
		copy(ref.classifiedFingerprint[:], classFingerprint)
		copy(ref.classifiedRankFingerprint[:], rankFingerprint)
		if segment != nil {
			ref.bestSegmentID = *segment
		}
		if (ref.excerptStatus == "metadata_only") != (ref.bestSegmentID == uuid.Nil) {
			err = ErrAutomaticWindowInvalid
			break
		}
		window.items = append(window.items, ref)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if errors.Is(err, ErrAutomaticWindowInvalid) {
			return automaticStoredWindow{}, err
		}
		return automaticStoredWindow{}, diagnostics.At(err)
	}
	if len(window.items) != count {
		return automaticStoredWindow{}, ErrAutomaticWindowInvalid
	}
	return window, nil
}
