package discovery

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"io"
	"sort"
	"time"

	"github.com/google/uuid"
)

// The encrypted payload is intentionally restricted to the deployed public
// taxonomy vocabulary and tier, never a query, requested phrase, or provider
// result. Storage and key injection are separate, still-private increments.
const maxTaxonomyMappingPlaintext = 4096
const maxTaxonomyMappingSealed = maxTaxonomyMappingPlaintext + 12 + 16 // GCM nonce + tag

type taxonomyMappingSealContext struct {
	owner, windowID  uuid.UUID
	queryFingerprint [32]byte
	scoreVersion     string
	orderVersion     string
	expiresAt        time.Time // use the database-returned window expiry
}

// validateSealedTaxonomyMapping refuses noncanonical, non-deployed or
// unsorted inputs. It does not interpret any untrusted phrase.
func validateSealedTaxonomyMapping(mapping []taxonomyCursorCriterion) error {
	if len(mapping) == 0 || len(mapping) > 28 {
		return ErrInvalidCandidate
	}
	emotions, themes := map[string]bool{}, map[string]bool{}
	for index, item := range mapping {
		if item.Label == "" || item.Match != "exact" && item.Match != "adjacent" {
			return ErrInvalidCandidate
		}
		switch item.Kind {
		case ScoreEmotion:
			emotions[item.Label] = true
		case ScoreTheme:
			themes[item.Label] = true
		default:
			return ErrInvalidCandidate
		}
		if index > 0 {
			previous := mapping[index-1]
			if previous.Kind > item.Kind || previous.Kind == item.Kind && previous.Label > item.Label ||
				previous.Kind == item.Kind && previous.Label == item.Label && previous.Match >= item.Match {
				return ErrInvalidCandidate
			}
		}
	}
	labels := func(source map[string]bool) []string {
		out := make([]string, 0, len(source))
		for label := range source {
			out = append(out, label)
		}
		sort.Strings(out)
		return out
	}
	return validateClassificationLabels(labels(emotions), labels(themes))
}

func (c taxonomyMappingSealContext) associatedData() ([]byte, error) {
	if c.owner == uuid.Nil || c.windowID == uuid.Nil || c.queryFingerprint == ([32]byte{}) ||
		c.scoreVersion != ScoreVersion || c.orderVersion != AutomaticOrderVersion || c.expiresAt.IsZero() {
		return nil, ErrInvalidCandidate
	}
	return json.Marshal(struct {
		Domain             string   `json:"domain"`
		Owner              string   `json:"owner"`
		Window             string   `json:"window"`
		QueryFingerprint   [32]byte `json:"query_fingerprint"`
		ScoreVersion       string   `json:"score_version"`
		OrderVersion       string   `json:"order_version"`
		ExpiryMicroseconds int64    `json:"expiry_microseconds"`
	}{"discovery-taxonomy-mapping-v1", c.owner.String(), c.windowID.String(), c.queryFingerprint,
		c.scoreVersion, c.orderVersion, c.expiresAt.UnixMicro()})
}

func taxonomyMappingAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 { // separate injected encryption key, no fallback to fingerprint key
		return nil, ErrInvalidCandidate
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidCandidate
	}
	return cipher.NewGCM(block)
}

// sealTaxonomyCursorMapping returns nonce || ciphertext || authenticated tag.
// GCM's tag is the keyed commitment to canonical mapping AND associated data.
func sealTaxonomyCursorMapping(key []byte, context taxonomyMappingSealContext, mapping []taxonomyCursorCriterion) ([]byte, error) {
	if err := validateSealedTaxonomyMapping(mapping); err != nil {
		return nil, err
	}
	aad, err := context.associatedData()
	if err != nil {
		return nil, err
	}
	plaintext, err := json.Marshal(mapping)
	if err != nil || len(plaintext) > maxTaxonomyMappingPlaintext {
		return nil, ErrInvalidCandidate
	}
	aead, err := taxonomyMappingAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, aad), nil
}

// openTaxonomyCursorMapping fails closed for a missing/rotated key, expired
// window, corruption, wrong owner/window/version/query fingerprint or any
// noncanonical payload. Do not surface ciphertext or crypto errors to clients.
func openTaxonomyCursorMapping(key []byte, context taxonomyMappingSealContext, now time.Time, sealed []byte) ([]taxonomyCursorCriterion, error) {
	if now.IsZero() || !now.Before(context.expiresAt) || len(sealed) < 12+16 || len(sealed) > maxTaxonomyMappingSealed {
		return nil, ErrAutomaticWindowInvalid
	}
	aad, err := context.associatedData()
	if err != nil {
		return nil, ErrAutomaticWindowInvalid
	}
	aead, err := taxonomyMappingAEAD(key)
	if err != nil {
		return nil, ErrAutomaticWindowInvalid
	}
	plaintext, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], aad)
	if err != nil || len(plaintext) > maxTaxonomyMappingPlaintext {
		return nil, ErrAutomaticWindowInvalid
	}
	var mapping []taxonomyCursorCriterion
	decoder := json.NewDecoder(bytes.NewReader(plaintext))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&mapping) != nil || decoder.Decode(new(any)) != io.EOF || validateSealedTaxonomyMapping(mapping) != nil {
		return nil, ErrAutomaticWindowInvalid
	}
	canonical, err := json.Marshal(mapping)
	if err != nil || !bytes.Equal(canonical, plaintext) {
		return nil, ErrAutomaticWindowInvalid
	}
	return mapping, nil
}
