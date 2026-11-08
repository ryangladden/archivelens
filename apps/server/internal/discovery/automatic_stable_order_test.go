package discovery

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticComparableCheckedDocumentsUseDocumentIDNotSourceOrder(t *testing.T) {
	low := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	high := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	stores, plan, _, _, _, _ := automaticTopicFixture()
	stores.Structured.Evidence = typedWindowEvidenceStub{types: map[uuid.UUID]string{low: "letter", high: "letter"}}
	plan.Emotions = nil
	plan.SemanticQuery = ""
	plan.Unserved = nil
	plan.DocumentTypes = []string{"letter"}
	for _, order := range [][]uuid.UUID{{high, low}, {low, high}} {
		stores.Structured.Metadata = windowMetadataStub{ids: order}
		result, err := stores.Load(context.Background(), uuid.New(), plan)
		if err != nil || len(result.Items) != 2 || result.Items[0].Candidate.DocumentID != low || result.Items[1].Candidate.DocumentID != high ||
			len(result.DocumentCriteria) != 2 || result.DocumentCriteria[0].DocumentID != low || result.DocumentCriteria[1].DocumentID != high ||
			result.Items[0].Candidate.TypeStatus != "verified" || result.Items[1].Candidate.TypeStatus != "verified" {
			t.Fatal("equal checked candidates changed order with source SQL order", result, err)
		}
	}
}
