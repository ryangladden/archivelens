package discovery

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// automaticCheckedMetadataPage holds only in-memory, currently permitted
// metadata for a checked slice. It has no Person, snippet, citation or public
// score and is NOT permission to serialize a browser card.
type automaticCheckedMetadataPage struct {
	slice      automaticCurrentDocumentSlice
	nextTicket string
}

// readCurrentMetadataPage checks all ordered document references, owner and
// current metadata in one repeatable-read snapshot. The next token is derived
// only after those checks and must match a position hash saved at creation.
// Successful reads make no writes, so simultaneous repeats share a position.
// On changed metadata/access the same transaction deletes the entire window
// and cascades its cursor hashes; a restored document cannot reopen its rank.
// A later HTTP result route still requires a reviewed response-read boundary.
func (s PostgresAutomaticWindows) readCurrentMetadataPage(ctx context.Context, user uuid.UUID, ticket string) (automaticCheckedMetadataPage, error) {
	if s.DB == nil || user == uuid.Nil {
		return automaticCheckedMetadataPage{}, ErrAutomaticWindowInvalid
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return automaticCheckedMetadataPage{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	window, err := s.lookupWindowTx(ctx, tx, user, ticket)
	if err != nil {
		return automaticCheckedMetadataPage{}, err
	}
	checked, err := checkCurrentDocumentSliceTx(ctx, tx, window, s.FingerprintKey, nil)
	if errors.Is(err, ErrStructuredEvidenceChanged) {
		// This is a current, permission-scoped evidence change, not a source
		// outage. Invalidate durably before returning a restart outcome; a
		// failure to delete/commit returns an infrastructure error, never refs.
		result, deleteErr := tx.Exec(ctx, `DELETE FROM discovery_result_windows WHERE id=$1 AND user_id=$2`, window.id, user)
		if deleteErr != nil {
			return automaticCheckedMetadataPage{}, diagnostics.At(deleteErr)
		}
		if result.RowsAffected() != 1 {
			return automaticCheckedMetadataPage{}, ErrAutomaticWindowInvalid
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return automaticCheckedMetadataPage{}, diagnostics.At(commitErr)
		}
		return automaticCheckedMetadataPage{}, ErrStructuredEvidenceChanged
	}
	if err != nil {
		return automaticCheckedMetadataPage{}, err
	}
	next := ""
	consumed := window.consumed + window.pageSize
	if consumed < len(window.items) {
		next, err = deriveAutomaticWindowTicket(s.FingerprintKey, window.cursorNonce, user, window.id, consumed, window.pageSize,
			window.expiresAt, window.queryFingerprint, window.profileFingerprint, window.scoreVersion, window.orderVersion)
		if err != nil {
			return automaticCheckedMetadataPage{}, ErrAutomaticWindowInvalid
		}
		secret, _ := base64.RawURLEncoding.DecodeString(next)
		hash := sha256.Sum256(secret)
		var saved []byte
		err = tx.QueryRow(ctx, `SELECT token_hash FROM discovery_result_window_cursors WHERE window_id=$1 AND consumed=$2`, window.id, consumed).Scan(&saved)
		if errors.Is(err, pgx.ErrNoRows) {
			return automaticCheckedMetadataPage{}, ErrAutomaticWindowInvalid
		}
		if err != nil {
			return automaticCheckedMetadataPage{}, diagnostics.At(err)
		}
		if len(saved) != 32 || subtle.ConstantTimeCompare(saved, hash[:]) != 1 {
			return automaticCheckedMetadataPage{}, ErrAutomaticWindowInvalid
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return automaticCheckedMetadataPage{}, diagnostics.At(err)
	}
	return automaticCheckedMetadataPage{slice: checked, nextTicket: next}, nil
}
