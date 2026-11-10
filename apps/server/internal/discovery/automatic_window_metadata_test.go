package discovery

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutomaticWindowMetadataSnapshotBindsExactStoredPrecision(t *testing.T) {
	doc := StructuredEvidence{DocumentID: uuid.New(), Title: "Private letter", DocumentType: "letter"}
	original := metadataSnapshotDigest(doc)
	key := bytes.Repeat([]byte{7}, 32)
	keyed, err := keyedMetadataFingerprint(key, original)
	if err != nil || keyed == original {
		t.Fatal("unkeyed private metadata persisted", err)
	}
	changed := doc
	changed.Title = "Other title"
	if metadataSnapshotDigest(changed) == original {
		t.Fatal("title change lost")
	}
	changed = doc
	changed.DocumentType = "journal"
	if metadataSnapshotDigest(changed) == original {
		t.Fatal("type change lost")
	}
	date := time.Date(1901, 1, 1, 0, 0, 0, 0, time.UTC)
	changed = doc
	changed.DocumentDate = &date
	changed.DatePrecision = "day"
	day := metadataSnapshotDigest(changed)
	changed.DatePrecision = "year"
	if metadataSnapshotDigest(changed) == day || day == original {
		t.Fatal("date precision change lost")
	}
	alternate := bytes.Repeat([]byte{8}, 32)
	different, err := keyedMetadataFingerprint(alternate, original)
	if err != nil || different == keyed {
		t.Fatal("deployment key did not bind fingerprint", err)
	}
	if _, err := keyedMetadataFingerprint(nil, original); err == nil {
		t.Fatal("missing key accepted")
	}
}
