package discovery

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// automaticCheckedTaxonomyPage is PRIVATE, in-memory evidence for only the
// requested ordinal slice. It is not a browser result or an HTTP write grant.
type automaticCheckedTaxonomyPage struct {
	metadata   []StructuredEvidence
	excerpts   []StructuredPassageText
	sources    []classifiedSourceReference
	supports   [][]taxonomyCursorCriterion
	nextTicket string
}

// readCurrentTaxonomyPage is the ONLY ticket-only taxonomy continuation path.
// A missing/corrupt seal or source/rank witness returns no page. A checked
// change deletes the whole owned window and cursor hashes before reporting
// restart; infrastructure or deletion failures never claim a restart.
func (s PostgresAutomaticWindows) readCurrentTaxonomyPage(ctx context.Context, owner uuid.UUID, ticket string) (automaticCheckedTaxonomyPage, error) {
	if s.DB == nil || owner == uuid.Nil {
		return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return automaticCheckedTaxonomyPage{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	window, err := s.lookupWindowTx(ctx, tx, owner, ticket)
	if err != nil {
		return automaticCheckedTaxonomyPage{}, err
	}
	page, err := s.checkCurrentTaxonomyPageTx(ctx, tx, window)
	if errors.Is(err, ErrStructuredEvidenceChanged) || errors.Is(err, ErrTaxonomyWorkLimit) {
		deleted, deleteErr := tx.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1 AND user_id=$2`, window.id, owner)
		if deleteErr != nil {
			return automaticCheckedTaxonomyPage{}, diagnostics.At(deleteErr)
		}
		if deleted.RowsAffected() != 1 {
			return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return automaticCheckedTaxonomyPage{}, diagnostics.At(commitErr)
		}
		return automaticCheckedTaxonomyPage{}, err
	}
	if err != nil {
		return automaticCheckedTaxonomyPage{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return automaticCheckedTaxonomyPage{}, diagnostics.At(err)
	}
	return page, nil
}

func (s PostgresAutomaticWindows) checkCurrentTaxonomyPageTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow) (automaticCheckedTaxonomyPage, error) {
	if window.id == uuid.Nil || window.owner == uuid.Nil || len(window.queryFingerprint) != 32 ||
		len(window.items) == 0 || len(window.items) > MaxStructuredDocuments || !window.taxonomyDependent || window.personDependent ||
		window.structuredStatus != "ok" || window.semanticStatus != "not_requested" || window.candidateLimited || window.semanticApproximate ||
		window.consumed < 0 || window.consumed >= len(window.items) {
		return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
	}
	var format *string
	var sealed []byte
	err := tx.QueryRow(ctx, `SELECT taxonomy_mapping_format,taxonomy_mapping_sealed FROM discovery_result_windows WHERE id=$1 AND user_id=$2 AND expires_at>now()`, window.id, window.owner).Scan(&format, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
	}
	if err != nil {
		return automaticCheckedTaxonomyPage{}, diagnostics.At(err)
	}
	if format == nil || *format != "aes256gcm-v1" {
		return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
	}
	var fingerprint [32]byte
	copy(fingerprint[:], window.queryFingerprint) // saved and ticket-bound, NEVER rebuilt from a fabricated plan
	mapping, err := openTaxonomyCursorMapping(s.MappingKey, taxonomyMappingSealContext{
		owner: window.owner, windowID: window.id, queryFingerprint: fingerprint,
		scoreVersion: window.scoreVersion, orderVersion: window.orderVersion, expiresAt: window.expiresAt,
	}, time.Now(), sealed)
	if err != nil {
		return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
	}
	for _, ref := range window.items {
		if ref.excerptStatus != "checked_classification" || !ref.classifiedSource.complete() ||
			ref.classifiedRankFingerprint == ([32]byte{}) || ref.classifiedFingerprint == ([32]byte{}) ||
			ref.metadataFingerprint == ([32]byte{}) {
			return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
		}
	}
	ranks, err := rankTaxonomyMappingTx(ctx, tx, window.owner, mapping, fingerprint, s.FingerprintKey)
	if errors.Is(err, ErrAutomaticCriteriaUnserved) {
		// A previously complete checked order cannot remain provable after a
		// 201st authorized candidate or whole-window work-budget overflow.
		return automaticCheckedTaxonomyPage{}, ErrTaxonomyWorkLimit
	}
	if err != nil {
		return automaticCheckedTaxonomyPage{}, err
	}
	if len(ranks) != len(window.items) {
		return automaticCheckedTaxonomyPage{}, ErrStructuredEvidenceChanged
	}
	for index, rank := range ranks {
		ref := window.items[index]
		if rank.documentID != ref.documentID || rank.selectedSegmentID != ref.bestSegmentID ||
			rank.classificationRunID != ref.classifiedSource.classificationRunID || rank.segmentationRunID != ref.classifiedSource.segmentationRunID ||
			subtle.ConstantTimeCompare(rank.fingerprint[:], ref.classifiedRankFingerprint[:]) != 1 {
			return automaticCheckedTaxonomyPage{}, ErrStructuredEvidenceChanged
		}
	}
	checked, err := loadOriginalTaxonomyDisplayTx(ctx, tx, window.owner, ranks)
	if errors.Is(err, ErrAutomaticCriteriaUnserved) {
		return automaticCheckedTaxonomyPage{}, ErrTaxonomyWorkLimit
	}
	if err != nil {
		return automaticCheckedTaxonomyPage{}, err
	}
	for index, item := range checked.items {
		saved := window.items[index]
		ref := item.ref
		if !ref.documentRevision.Equal(saved.documentRevision) || ref.classifiedSource != saved.classifiedSource ||
			ref.excerptStatus != saved.excerptStatus || ref.bestSegmentID != saved.bestSegmentID || ref.documentID != saved.documentID {
			return automaticCheckedTaxonomyPage{}, ErrStructuredEvidenceChanged
		}
		metadata, metaErr := keyedMetadataFingerprint(s.FingerprintKey, ref.metadataDigest)
		if metaErr != nil {
			return automaticCheckedTaxonomyPage{}, metaErr
		}
		excerpt, excerptErr := keyedClassifiedExcerptFingerprint(s.FingerprintKey, window.owner, window.id, index, ref, ref.classifiedWitness)
		if excerptErr != nil {
			return automaticCheckedTaxonomyPage{}, excerptErr
		}
		if subtle.ConstantTimeCompare(metadata[:], saved.metadataFingerprint[:]) != 1 ||
			subtle.ConstantTimeCompare(excerpt[:], saved.classifiedFingerprint[:]) != 1 {
			return automaticCheckedTaxonomyPage{}, ErrStructuredEvidenceChanged
		}
	}
	end := window.consumed + window.pageSize
	if end > len(window.items) {
		end = len(window.items)
	}
	next := ""
	if end < len(window.items) {
		next, err = deriveAutomaticWindowTicket(s.FingerprintKey, window.cursorNonce, window.owner, window.id, end, window.pageSize,
			window.expiresAt, window.queryFingerprint, window.profileFingerprint, window.scoreVersion, window.orderVersion)
		if err != nil {
			return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
		}
		secret, _ := base64.RawURLEncoding.DecodeString(next)
		hash := sha256.Sum256(secret)
		var stored []byte
		err = tx.QueryRow(ctx, `SELECT token_hash FROM discovery_result_window_cursors WHERE window_id=$1 AND consumed=$2`, window.id, end).Scan(&stored)
		if errors.Is(err, pgx.ErrNoRows) {
			return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
		}
		if err != nil {
			return automaticCheckedTaxonomyPage{}, diagnostics.At(err)
		}
		if len(stored) != 32 || subtle.ConstantTimeCompare(hash[:], stored) != 1 {
			return automaticCheckedTaxonomyPage{}, ErrAutomaticWindowInvalid
		}
	}
	result := automaticCheckedTaxonomyPage{metadata: append([]StructuredEvidence(nil), checked.metadata[window.consumed:end]...),
		excerpts: append([]StructuredPassageText(nil), checked.excerpts[window.consumed:end]...), nextTicket: next,
		sources: make([]classifiedSourceReference, 0, end-window.consumed), supports: make([][]taxonomyCursorCriterion, 0, end-window.consumed)}
	for _, item := range checked.items[window.consumed:end] {
		result.sources = append(result.sources, item.ref.classifiedSource)
		result.supports = append(result.supports, item.supports)
	}
	return result, nil
}
