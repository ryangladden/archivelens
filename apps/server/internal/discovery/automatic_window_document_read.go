package discovery

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// automaticCurrentDocumentSlice verifies ONLY current document permission and
// document.updated_at for a bounded ordinal slice. It contains no title,
// Person, excerpt, page or cached score. It is NOT a deliverable result:
// ranking-dependent Person/segment/classification/citation checks must join
// this same transaction before any public page could be constructed.
type automaticCurrentDocumentSlice struct {
	refs                []automaticWindowItemRef
	consumed            int
	end                 int
	candidateLimited    bool
	semanticApproximate bool
}

func (s PostgresAutomaticWindows) readCurrentDocumentSlice(ctx context.Context, user uuid.UUID, ticket string) (automaticCurrentDocumentSlice, error) {
	if s.DB == nil || user == uuid.Nil {
		return automaticCurrentDocumentSlice{}, ErrAutomaticWindowInvalid
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return automaticCurrentDocumentSlice{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	window, err := s.lookupWindowTx(ctx, tx, user, ticket)
	if err != nil {
		return automaticCurrentDocumentSlice{}, err
	}
	checked, err := checkCurrentDocumentSliceTx(ctx, tx, window)
	if err != nil {
		return automaticCurrentDocumentSlice{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return automaticCurrentDocumentSlice{}, diagnostics.At(err)
	}
	return checked, nil
}

// The ticket lookup MUST run in this same repeatable-read transaction first.
// A permission revocation committed after this snapshot is visible to the
// NEXT transaction, not retroactively to a read already in progress.
func checkCurrentDocumentSliceTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow) (automaticCurrentDocumentSlice, error) {
	// This narrow reader cannot revalidate Person-dependent ranking, active
	// segments, classifications or citations. Refuse those shapes outright.
	if window.personDependent || window.structuredStatus != "ok" || window.semanticStatus != "not_requested" ||
		window.candidateLimited || window.semanticApproximate {
		return automaticCurrentDocumentSlice{}, ErrAutomaticCriteriaUnserved
	}
	for _, ref := range window.items {
		if ref.excerptStatus != "metadata_only" {
			return automaticCurrentDocumentSlice{}, ErrAutomaticCriteriaUnserved
		}
	}
	end := window.consumed + window.pageSize
	if end > len(window.items) {
		end = len(window.items)
	}
	if window.consumed >= end {
		return automaticCurrentDocumentSlice{}, ErrAutomaticWindowInvalid
	}
	refs := window.items[window.consumed:end]
	ids := make([]uuid.UUID, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.documentID)
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.updated_at FROM documents d
  JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
  WHERE d.id=ANY($2::uuid[]) AND d.upload_state='uploaded' AND d.medium='visual'`, window.owner, ids)
	if err != nil {
		return automaticCurrentDocumentSlice{}, diagnostics.At(err)
	}
	revisions := map[uuid.UUID]time.Time{}
	for rows.Next() {
		var id uuid.UUID
		var updated time.Time
		if err = rows.Scan(&id, &updated); err != nil {
			break
		}
		_, duplicate := revisions[id]
		if id == uuid.Nil || updated.IsZero() || duplicate {
			err = ErrStructuredEvidenceChanged
			break
		}
		revisions[id] = updated
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if err == ErrStructuredEvidenceChanged {
			return automaticCurrentDocumentSlice{}, err
		}
		return automaticCurrentDocumentSlice{}, diagnostics.At(err)
	}
	if len(revisions) != len(refs) {
		return automaticCurrentDocumentSlice{}, ErrStructuredEvidenceChanged
	}
	for _, ref := range refs {
		if !revisions[ref.documentID].Equal(ref.documentRevision) {
			return automaticCurrentDocumentSlice{}, ErrStructuredEvidenceChanged
		}
	}
	return automaticCurrentDocumentSlice{refs: append([]automaticWindowItemRef(nil), refs...), consumed: window.consumed, end: end,
		candidateLimited: window.candidateLimited, semanticApproximate: window.semanticApproximate}, nil
}
