package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestMergeStructuredSourcesReservesBothAuthorizedWindowsAndReportsTruncation(t *testing.T) {
	metadata, taxonomy := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}}, CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}}
	for i := 0; i < MaxStructuredDocuments; i++ {
		metadata.Items = append(metadata.Items, uuid.New())
		taxonomy.Items = append(taxonomy.Items, uuid.New())
	}
	taxonomy.Items[0] = metadata.Items[0] // same document in both independent sources
	got, err := MergeStructuredSources(metadata, taxonomy)
	if err != nil || len(got.Items) != MaxStructuredDocuments || !got.CandidateLimited {
		t.Fatalf("cross-source window: %v %+v", err, got)
	}
	for i := 0; i < PreferredAuthorDocumentQuota; i++ {
		if got.Items[i] != metadata.Items[i] {
			t.Fatal("metadata's author reservation lost")
		}
	}
	for i := PreferredAuthorDocumentQuota; i < PreferredAuthorDocumentQuota+50; i++ {
		if got.Items[i] != taxonomy.Items[i-PreferredAuthorDocumentQuota+1] {
			t.Fatal("taxonomy-only reservation lost or duplicated")
		}
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range got.Items {
		if seen[id] {
			t.Fatal("duplicate document earned extra slots")
		}
		seen[id] = true
	}
	identical := CandidateSelection[uuid.UUID]{Items: metadata.Items}
	got, err = MergeStructuredSources(metadata, identical)
	if err != nil || len(got.Items) != MaxStructuredDocuments || got.CandidateLimited {
		t.Fatal("complete duplicate sources falsely truncated", err)
	}
	got, err = MergeStructuredSources(CandidateSelection[uuid.UUID]{CandidateLimited: true}, CandidateSelection[uuid.UUID]{})
	if err != nil || !got.CandidateLimited || len(got.Items) != 0 {
		t.Fatal("source truncation was lost")
	}
	for _, bad := range []CandidateSelection[uuid.UUID]{
		{Items: []uuid.UUID{uuid.Nil}},
		{Items: []uuid.UUID{metadata.Items[0], metadata.Items[0]}},
		{Items: make([]uuid.UUID, MaxStructuredDocuments+1)},
	} {
		if _, err := MergeStructuredSources(bad, CandidateSelection[uuid.UUID]{}); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatal("invalid source accepted", err)
		}
	}
}
