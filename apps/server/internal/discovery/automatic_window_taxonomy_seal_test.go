package discovery

import (
	"bytes"
	"crypto/rand"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTaxonomyMappingSealIsBoundedAndOwnerScoped(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	context := taxonomyMappingSealContext{owner: uuid.New(), windowID: uuid.New(), queryFingerprint: [32]byte{1},
		scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion, expiresAt: now.Add(15 * time.Minute)}
	mapping := []taxonomyCursorCriterion{{Kind: ScoreEmotion, Label: "joy", Match: "adjacent"}, {Kind: ScoreEmotion, Label: "joy", Match: "exact"}, {Kind: ScoreTheme, Label: "family_life", Match: "exact"}}
	sealed, err := sealTaxonomyCursorMapping(key, context, mapping)
	if err != nil || len(sealed) < 28 || len(sealed) > maxTaxonomyMappingSealed {
		t.Fatal("valid mapping could not seal", err)
	}
	again, err := sealTaxonomyCursorMapping(key, context, mapping)
	if err != nil || bytes.Equal(sealed, again) {
		t.Fatal("mapping nonce was reused", err)
	}
	opened, err := openTaxonomyCursorMapping(key, context, now, sealed)
	if err != nil || !reflect.DeepEqual(opened, mapping) {
		t.Fatal("valid sealed mapping could not open", err)
	}
	refuse := func(label string, key []byte, context taxonomyMappingSealContext, at time.Time, data []byte) {
		t.Helper()
		if got, err := openTaxonomyCursorMapping(key, context, at, data); !errors.Is(err, ErrAutomaticWindowInvalid) || len(got) != 0 {
			t.Fatal(label, "escaped fail-closed seal", err)
		}
	}
	refuse("absent payload", key, context, now, nil)
	refuse("key absent", nil, context, now, sealed)
	refuse("rotated key", bytes.Repeat([]byte{8}, 32), context, now, sealed)
	refuse("expired", key, context, context.expiresAt, sealed)
	altered := append([]byte(nil), sealed...)
	altered[len(altered)-1] ^= 1
	refuse("tampered tag", key, context, now, altered)
	altered = append([]byte(nil), sealed...)
	altered[0] ^= 1
	refuse("tampered nonce", key, context, now, altered)
	other := context
	other.owner = uuid.New()
	refuse("wrong owner", key, other, now, sealed)
	other = context
	other.windowID = uuid.New()
	refuse("wrong window", key, other, now, sealed)
	other = context
	other.queryFingerprint[0] ^= 1
	refuse("wrong query fingerprint", key, other, now, sealed)
	other = context
	other.scoreVersion = "different"
	refuse("wrong version", key, other, now, sealed)
	other = context
	other.expiresAt = context.expiresAt.Add(time.Second)
	refuse("extended expiry", key, other, now, sealed)
	refuse("oversize", key, context, now, bytes.Repeat([]byte{1}, maxTaxonomyMappingSealed+1))
	bad := append([]taxonomyCursorCriterion(nil), mapping...)
	bad[0].Label = "unapproved_private_term"
	if _, err := sealTaxonomyCursorMapping(key, context, bad); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unapproved label sealed", err)
	}
	bad = append([]taxonomyCursorCriterion(nil), mapping...)
	bad[0], bad[1] = bad[1], bad[0]
	if _, err := sealTaxonomyCursorMapping(key, context, bad); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unsorted mapping sealed", err)
	}
	if _, err := sealTaxonomyCursorMapping(key, context, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("empty mapping sealed", err)
	}
	// Even authenticated ciphertext with an extra field cannot widen the
	// allowed mapping schema (for example to include query text).
	aead, err := taxonomyMappingAEAD(key)
	if err != nil {
		t.Fatal(err)
	}
	aad, err := context.associatedData()
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	forged := aead.Seal(nonce, nonce, []byte(`[{"Kind":"emotion","Label":"joy","Match":"exact","Query":"private"}]`), aad)
	refuse("authenticated extra field", key, context, now, forged)
}
