package discovery

import (
	"bytes"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticWindowFingerprintBindsOwnerPlanVersionsAndProfileWithoutPlaintext(t *testing.T) {
	user, other := uuid.New(), uuid.New()
	key := bytes.Repeat([]byte{7}, 32)
	plan := AutomaticCriteriaPlan{Query: "letters mentioning private Bea"}
	base, err := fingerprintAutomaticWindow(user, plan, nil, key)
	again, repeatErr := fingerprintAutomaticWindow(user, plan, nil, key)
	if err != nil || repeatErr != nil || len(base) != 32 || !bytes.Equal(base, again) || bytes.Contains(base, []byte(plan.Query)) {
		t.Fatal("same validated request was not an opaque keyed digest", err, repeatErr)
	}
	alternate, err := fingerprintAutomaticWindow(other, plan, nil, key)
	if err != nil || bytes.Equal(base, alternate) {
		t.Fatal("another user reused query fingerprint", err)
	}
	plan.Query = "letters mentioning private Cal"
	alternate, err = fingerprintAutomaticWindow(user, plan, nil, key)
	if err != nil || bytes.Equal(base, alternate) {
		t.Fatal("edited wording reused old window", err)
	}
	plan.Query = "letters mentioning private Bea"
	provenance := AutomaticSemanticProvenance{ProviderType: "ollama", Model: "model", ModelVersion: "v1", QueryVectorSHA256: "abc"}
	alternate, err = fingerprintAutomaticWindow(user, plan, &provenance, key)
	if err != nil || bytes.Equal(base, alternate) {
		t.Fatal("embedding profile was not bound", err)
	}
	provenance.ModelVersion = "v2"
	changed, err := fingerprintAutomaticWindow(user, plan, &provenance, key)
	if err != nil || bytes.Equal(alternate, changed) {
		t.Fatal("changed model profile reused old window", err)
	}
	differentKey, err := fingerprintAutomaticWindow(user, plan, nil, bytes.Repeat([]byte{8}, 32))
	if err != nil || bytes.Equal(base, differentKey) {
		t.Fatal("digest was not keyed", err)
	}
	if _, err := fingerprintAutomaticWindow(user, plan, nil, []byte("short")); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("short key accepted", err)
	}
}
