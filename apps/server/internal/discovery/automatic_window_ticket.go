package discovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// deriveAutomaticWindowTicket returns an opaque 256-bit keyed, per-window
// pseudorandom ticket. The 256-bit nonce is random per window; only its HMAC
// output is sent to the browser, and only SHA-256(output) is saved as a cursor.
// Repeating an authenticated ordinal produces the SAME ticket, even across
// API instances sharing the same injected key. This does not authorize content.
func deriveAutomaticWindowTicket(key, nonce []byte, user, window uuid.UUID, consumed, pageSize int, expiry time.Time,
	queryFingerprint, profileFingerprint []byte, scoreVersion, orderVersion string) (string, error) {
	if len(key) < 32 || len(nonce) != 32 || user == uuid.Nil || window == uuid.Nil || consumed < 1 || consumed > MaxStructuredDocuments ||
		pageSize < 1 || pageSize > MaxResultPageSize || len(queryFingerprint) != 32 ||
		profileFingerprint != nil && len(profileFingerprint) != 32 || expiry.IsZero() || scoreVersion == "" || orderVersion == "" {
		return "", ErrInvalidCandidate
	}
	input, err := json.Marshal(struct {
		Domain             string    `json:"domain"`
		Nonce              []byte    `json:"nonce"`
		Owner              uuid.UUID `json:"owner"`
		Window             uuid.UUID `json:"window"`
		Consumed           int       `json:"consumed"`
		PageSize           int       `json:"page_size"`
		ExpiresAt          time.Time `json:"expires_at"`
		QueryFingerprint   []byte    `json:"query_fingerprint"`
		ProfileFingerprint []byte    `json:"profile_fingerprint"`
		ScoreVersion       string    `json:"score_version"`
		OrderVersion       string    `json:"order_version"`
	}{"discovery-window-ticket-v1", nonce, user, window, consumed, pageSize, expiry, queryFingerprint, profileFingerprint, scoreVersion, orderVersion})
	if err != nil {
		return "", ErrInvalidCandidate
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(input)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
