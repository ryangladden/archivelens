package discovery

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestClassifiedExcerptWitnessIsKeyedAndRefusesTruncatedPages(t *testing.T) {
	owner, windowID, doc, segment := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	text := StructuredPassageText{DocumentID: doc, SegmentID: segment, Snippet: "short excerpt", Pages: []int{2},
		contentDigest: sha256.Sum256([]byte("short excerpt with a private tail"))}
	witness, err := excerptWitness(text)
	if err != nil {
		t.Fatal(err)
	}
	ref := automaticWindowItemRef{documentID: doc, bestSegmentID: segment, excerptStatus: "checked_classification",
		classifiedSource: classifiedSourceReference{classificationRunID: uuid.New(), segmentationRunID: uuid.New(), firstSpanID: uuid.New(), lastSpanID: uuid.New()}}
	key := bytes.Repeat([]byte{11}, 32)
	first, err := keyedClassifiedExcerptFingerprint(key, owner, windowID, 0, ref, witness)
	if err != nil || first == witness.contentDigest || first == witness.pagesDigest {
		t.Fatal("unkeyed excerpt material entered the stored fingerprint", err)
	}
	changed := text
	changed.Pages = []int{3}
	pageWitness, err := excerptWitness(changed)
	if err != nil {
		t.Fatal(err)
	}
	pageFingerprint, err := keyedClassifiedExcerptFingerprint(key, owner, windowID, 0, ref, pageWitness)
	if err != nil || pageFingerprint == first {
		t.Fatal("changed citation kept its saved witness", err)
	}
	changed = text
	changed.contentDigest = sha256.Sum256([]byte("short excerpt with another private tail"))
	contentWitness, err := excerptWitness(changed)
	if err != nil {
		t.Fatal(err)
	}
	contentFingerprint, err := keyedClassifiedExcerptFingerprint(key, owner, windowID, 0, ref, contentWitness)
	if err != nil || contentFingerprint == first {
		t.Fatal("hidden text change kept its saved witness", err)
	}
	other, err := keyedClassifiedExcerptFingerprint(bytes.Repeat([]byte{12}, 32), owner, windowID, 0, ref, witness)
	if err != nil || other == first {
		t.Fatal("key rotation kept a usable witness", err)
	}
	other, err = keyedClassifiedExcerptFingerprint(key, uuid.New(), windowID, 0, ref, witness)
	if err != nil || other == first {
		t.Fatal("different owner reused saved witness", err)
	}
	other, err = keyedClassifiedExcerptFingerprint(key, owner, uuid.New(), 0, ref, witness)
	if err != nil || other == first {
		t.Fatal("different window reused saved witness", err)
	}
	other, err = keyedClassifiedExcerptFingerprint(key, owner, windowID, 1, ref, witness)
	if err != nil || other == first {
		t.Fatal("different ordinal reused saved witness", err)
	}
	changed = text
	changed.PagesLimited = true
	if _, err := excerptWitness(changed); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("truncated citation list became a complete witness", err)
	}
	changed = text
	changed.contentDigest = [32]byte{}
	if _, err := excerptWitness(changed); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("unproved full content became a saved witness", err)
	}
}
