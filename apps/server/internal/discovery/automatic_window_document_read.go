package discovery

import (
	"context"
	"crypto/subtle"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// automaticCurrentDocumentSlice verifies ONLY current document permission and
// metadata for a bounded ordinal slice. Current titles/dates stay in memory,
// ordered and unexported; no title is stored in window rows. It has no Person,
// excerpt, page or cached score. It is NOT a deliverable result:
// ranking-dependent Person/segment/classification/citation checks must join
// this same transaction before any public page could be constructed.
type automaticCurrentDocumentSlice struct {
	refs                []automaticWindowItemRef
	metadata            []StructuredEvidence // ONLY currently permitted and snapshot-checked docs on this slice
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
	checked, err := checkCurrentDocumentSliceTx(ctx, tx, window, s.FingerprintKey, nil)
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
func checkCurrentDocumentSliceTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow, key []byte, validate func(StructuredEvidence) error) (automaticCurrentDocumentSlice, error) {
	// This narrow reader cannot revalidate Person-dependent ranking, active
	// segments, classifications or citations. Refuse those shapes outright.
	if window.personDependent || window.taxonomyDependent || window.structuredStatus != "ok" || window.semanticStatus != "not_requested" ||
		window.candidateLimited || window.semanticApproximate {
		return automaticCurrentDocumentSlice{}, ErrAutomaticCriteriaUnserved
	}
	for _, ref := range window.items {
		if ref.excerptStatus != "metadata_only" {
			return automaticCurrentDocumentSlice{}, ErrAutomaticCriteriaUnserved
		}
	}
	return checkCurrentDocumentsTx(ctx, tx, window, key, validate)
}

// checkCurrentDocumentsTx is shared by private, NON-deliverable evidence
// checks. Callers must enforce their own lane/ranking guards first. It never
// turns current metadata into a grant for a passage or taxonomy result.
func checkCurrentDocumentsTx(ctx context.Context, tx pgx.Tx, window automaticStoredWindow, key []byte, validate func(StructuredEvidence) error) (automaticCurrentDocumentSlice, error) {
	end := window.consumed + window.pageSize
	if end > len(window.items) {
		end = len(window.items)
	}
	if window.consumed >= end {
		return automaticCurrentDocumentSlice{}, ErrAutomaticWindowInvalid
	}
	// An earlier ordinal can change the meaning of this saved order. Check
	// ALL bounded references in the same snapshot, not just this page.
	allRefs := window.items
	ids := make([]uuid.UUID, 0, len(allRefs))
	for _, ref := range allRefs {
		ids = append(ids, ref.documentID)
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.title,d.document_type,d.document_date,coalesce(d.document_date_precision,''),d.updated_at FROM documents d
  JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
  WHERE d.id=ANY($2::uuid[]) AND d.upload_state='uploaded' AND d.medium='visual'`, window.owner, ids)
	if err != nil {
		return automaticCurrentDocumentSlice{}, diagnostics.At(err)
	}
	current := map[uuid.UUID]StructuredEvidence{}
	for rows.Next() {
		var doc StructuredEvidence
		if err = rows.Scan(&doc.DocumentID, &doc.Title, &doc.DocumentType, &doc.DocumentDate, &doc.DatePrecision, &doc.UpdatedAt); err != nil {
			break
		}
		_, duplicate := current[doc.DocumentID]
		if doc.DocumentID == uuid.Nil || doc.UpdatedAt.IsZero() || duplicate {
			err = ErrStructuredEvidenceChanged
			break
		}
		current[doc.DocumentID] = doc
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
	if len(current) != len(allRefs) {
		return automaticCurrentDocumentSlice{}, ErrStructuredEvidenceChanged
	}
	for _, ref := range allRefs {
		doc := current[ref.documentID]
		fingerprint, fingerprintErr := keyedMetadataFingerprint(key, metadataSnapshotDigest(doc))
		if fingerprintErr != nil {
			return automaticCurrentDocumentSlice{}, fingerprintErr
		}
		if !doc.UpdatedAt.Equal(ref.documentRevision) || subtle.ConstantTimeCompare(fingerprint[:], ref.metadataFingerprint[:]) != 1 {
			return automaticCurrentDocumentSlice{}, ErrStructuredEvidenceChanged
		}
		if validate != nil {
			if err := validate(doc); err != nil {
				return automaticCurrentDocumentSlice{}, err
			}
		}
	}
	selected := append([]automaticWindowItemRef(nil), allRefs[window.consumed:end]...)
	metadata := make([]StructuredEvidence, 0, len(selected))
	for _, ref := range selected {
		metadata = append(metadata, current[ref.documentID])
	}
	return automaticCurrentDocumentSlice{refs: selected, metadata: metadata, consumed: window.consumed, end: end,
		candidateLimited: window.candidateLimited, semanticApproximate: window.semanticApproximate}, nil
}
