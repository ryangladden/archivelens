package discovery

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutomaticWindowTicketDerivationBindsOwnerPositionAndVersion(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	nonce := bytes.Repeat([]byte{9}, 32)
	user, other, window := uuid.New(), uuid.New(), uuid.New()
	expiry := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	query := bytes.Repeat([]byte{4}, 32)
	derive := func(owner uuid.UUID, consumed int, version string) (string, error) {
		return deriveAutomaticWindowTicket(key, nonce, owner, window, consumed, 1, expiry, query, nil, ScoreVersion, version)
	}
	first, err := derive(user, 1, AutomaticOrderVersion)
	same, againErr := derive(user, 1, AutomaticOrderVersion)
	if err != nil || againErr != nil || len(first) != 43 || first != same {
		t.Fatal("same internal ordinal failed idempotent ticket derivation", err, againErr)
	}
	for _, change := range []struct {
		owner    uuid.UUID
		consumed int
		version  string
	}{{other, 1, AutomaticOrderVersion}, {user, 2, AutomaticOrderVersion}, {user, 1, "new-order"}} {
		next, err := derive(change.owner, change.consumed, change.version)
		if err != nil || next == first {
			t.Fatal("owner/ordinal/version reused a ticket", next, err)
		}
	}
	if ticket, err := deriveAutomaticWindowTicket(key, []byte("too short"), user, window, 1, 1, expiry, query, nil, ScoreVersion, AutomaticOrderVersion); err != ErrInvalidCandidate || ticket != "" {
		t.Fatal("short random nonce accepted", ticket, err)
	}
}
