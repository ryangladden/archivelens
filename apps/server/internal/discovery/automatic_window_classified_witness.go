package discovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"

	"github.com/google/uuid"
)

// Only non-text in-process intermediates. Both digests must be HMAC'd before
// storage; neither a segment digest nor a page-list digest is a permission
// grant or evidence of complete classification/taxonomy ranking.
type classifiedExcerptWitness struct {
	contentDigest [32]byte
	pagesDigest   [32]byte
}

func excerptWitness(text StructuredPassageText) (classifiedExcerptWitness, error) {
	if text.DocumentID == uuid.Nil || text.SegmentID == uuid.Nil || text.contentDigest == ([32]byte{}) || text.PagesLimited ||
		validateStructuredPassageTexts([]ClassifiedSegment{{DocumentID: text.DocumentID, SegmentID: text.SegmentID}}, []StructuredPassageText{text}) != nil {
		return classifiedExcerptWitness{}, ErrStructuredEvidenceChanged
	}
	// Canonicalize nil and empty: both mean no verified linked pages.
	pages := text.Pages
	if pages == nil {
		pages = []int{}
	}
	encoded, err := json.Marshal(pages)
	if err != nil {
		return classifiedExcerptWitness{}, ErrStructuredEvidenceChanged
	}
	return classifiedExcerptWitness{contentDigest: text.contentDigest, pagesDigest: sha256.Sum256(encoded)}, nil
}

func keyedClassifiedExcerptFingerprint(key []byte, owner, windowID uuid.UUID, ordinal int, ref automaticWindowItemRef, witness classifiedExcerptWitness) ([32]byte, error) {
	if len(key) < 32 || owner == uuid.Nil || windowID == uuid.Nil || ordinal < 0 || ordinal >= MaxStructuredDocuments ||
		ref.documentID == uuid.Nil || ref.bestSegmentID == uuid.Nil ||
		ref.excerptStatus != "checked_classification" || !ref.classifiedSource.complete() ||
		witness.contentDigest == ([32]byte{}) || witness.pagesDigest == ([32]byte{}) {
		return [32]byte{}, ErrInvalidCandidate
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("discovery-classified-excerpt-v1\x00"))
	mac.Write(windowID[:])
	mac.Write([]byte{byte(ordinal >> 8), byte(ordinal)})
	for _, id := range []uuid.UUID{owner, ref.documentID, ref.bestSegmentID, ref.classifiedSource.classificationRunID,
		ref.classifiedSource.segmentationRunID, ref.classifiedSource.firstSpanID, ref.classifiedSource.lastSpanID} {
		mac.Write(id[:])
	}
	mac.Write(witness.contentDigest[:])
	mac.Write(witness.pagesDigest[:])
	var fingerprint [32]byte
	copy(fingerprint[:], mac.Sum(nil))
	return fingerprint, nil
}
