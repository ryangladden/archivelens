package discovery

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// originalCreatedTaxonomyWindow is a private checked creation handoff. The
// first slice is in memory only; it is NOT an HTTP authorization/write grant.
type originalCreatedTaxonomyWindow struct {
	first      originalTaxonomyDisplay
	nextTicket string
}

// createOriginalTaxonomyWindow chooses the eligible taxonomy-only candidate
// set, complete-run rank, metadata and full excerpts in the SAME repeatable-
// read transaction that inserts the keyed rank and excerpt witnesses. It does
// not accept browser references or a previously ranked slice. Unsupported and
// capped shapes fail; a checked zero-candidate snapshot succeeds without a
// window or ticket. The ticket-only taxonomy reader separately checks every
// ordinal; creation alone is not a public response grant.
func (s PostgresAutomaticWindows) createOriginalTaxonomyWindow(ctx context.Context, owner uuid.UUID, plan AutomaticCriteriaPlan, pageSize int) (originalCreatedTaxonomyWindow, error) {
	if s.DB == nil || pageSize < 1 || pageSize > MaxResultPageSize || len(s.MappingKey) != 32 ||
		len(s.FingerprintKey) < 32 || subtle.ConstantTimeCompare(s.MappingKey, s.FingerprintKey) == 1 {
		return originalCreatedTaxonomyWindow{}, ErrInvalidCandidate
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return originalCreatedTaxonomyWindow{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	ranked, err := rankOriginalTaxonomyOnlyTx(ctx, tx, owner, plan, s.FingerprintKey)
	if err != nil {
		return originalCreatedTaxonomyWindow{}, err
	}
	if len(ranked) == 0 {
		// A complete authorized zero-candidate read is a genuine empty search.
		// It needs no saved window, cursor, or eviction.
		if err := tx.Commit(ctx); err != nil {
			return originalCreatedTaxonomyWindow{}, diagnostics.At(err)
		}
		return originalCreatedTaxonomyWindow{}, nil
	}
	checked, err := loadOriginalTaxonomyDisplayTx(ctx, tx, owner, ranked)
	if err != nil {
		return originalCreatedTaxonomyWindow{}, err
	}
	refs := automaticWindowReferences{owner: owner, scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion,
		structuredStatus: "ok", semanticStatus: "not_requested", taxonomyDependent: true,
		items: make([]automaticWindowItemRef, 0, len(checked.items))}
	fingerprints := make([][32]byte, 0, len(checked.items))
	for _, item := range checked.items {
		refs.items = append(refs.items, item.ref)
		fingerprints = append(fingerprints, item.rankFingerprint)
	}
	queryFingerprint, err := fingerprintAutomaticWindow(owner, plan, nil, s.FingerprintKey)
	if err != nil {
		return originalCreatedTaxonomyWindow{}, err
	}
	mapping, err := canonicalTaxonomyCursorMapping(plan)
	if err != nil {
		return originalCreatedTaxonomyWindow{}, err
	}
	ticket, err := s.insertWindowTx(ctx, tx, refs, pageSize, queryFingerprint, nil, fingerprints, mapping, nil)
	if err != nil {
		return originalCreatedTaxonomyWindow{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return originalCreatedTaxonomyWindow{}, diagnostics.At(err)
	}
	end := pageSize
	if end > len(checked.items) {
		end = len(checked.items)
	}
	checked.items, checked.metadata, checked.excerpts = checked.items[:end], checked.metadata[:end], checked.excerpts[:end]
	return originalCreatedTaxonomyWindow{first: checked, nextTicket: ticket}, nil
}
