package discovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
)

// metadataSnapshotDigest is only an in-process intermediate. It MUST NOT be
// persisted: dates/types are enumerable, and an unkeyed hash would disclose
// private metadata by dictionary attack. The DB stores only its keyed HMAC.
func metadataSnapshotDigest(doc StructuredEvidence) [32]byte {
	date := ""
	if doc.DocumentDate != nil {
		date = doc.DocumentDate.Format("2006-01-02")
	}
	encoded, _ := json.Marshal(struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Type      string `json:"type"`
		Date      string `json:"date"`
		Precision string `json:"precision"`
	}{doc.DocumentID.String(), doc.Title, doc.DocumentType, date, doc.DatePrecision})
	return sha256.Sum256(encoded)
}

func keyedMetadataFingerprint(key []byte, digest [32]byte) ([32]byte, error) {
	if len(key) < 32 || digest == ([32]byte{}) {
		return [32]byte{}, ErrInvalidCandidate
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("discovery-document-metadata-v1\x00"))
	mac.Write(digest[:])
	var result [32]byte
	copy(result[:], mac.Sum(nil))
	return result, nil
}
