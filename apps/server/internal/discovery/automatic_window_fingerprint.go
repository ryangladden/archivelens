package discovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"

	"github.com/google/uuid"
)

// fingerprintAutomaticWindow binds a validated internal plan, owner and exact
// ranking/embedding provenance without persisting any raw query, Person alias
// or query vector. Callers MUST supply a shared deployment secret from a
// secret manager (32 bytes or more), not a committed/config-example key.
// A digest alone is not a cursor and grants no permission to a document.
func fingerprintAutomaticWindow(user uuid.UUID, plan AutomaticCriteriaPlan, provenance *AutomaticSemanticProvenance, key []byte) ([]byte, error) {
	if user == uuid.Nil || len(key) < 32 || !validText(plan.Query, 200) || plan.Query == "" {
		return nil, ErrInvalidCandidate
	}
	payload, err := json.Marshal(struct {
		Owner              uuid.UUID                    `json:"owner"`
		Plan               AutomaticCriteriaPlan        `json:"plan"`
		ScoreVersion       string                       `json:"score_version"`
		OrderVersion       string                       `json:"order_version"`
		SemanticProvenance *AutomaticSemanticProvenance `json:"semantic_provenance"`
	}{user, plan, ScoreVersion, AutomaticOrderVersion, provenance})
	if err != nil {
		return nil, ErrInvalidCandidate
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	return mac.Sum(nil), nil
}
