package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticPrivateWindowReferencesContainOnlyOrderedIDsAndEvidenceKinds(t *testing.T) {
	stores, plan, _, _, _, _ := automaticTopicFixture()
	user := uuid.New()
	w, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(w.Items) != 2 {
		t.Fatal("missing checked window", w, err)
	}
	refs, err := referencesForAutomaticWindow(w)
	if err != nil || refs.owner != user || refs.scoreVersion != ScoreVersion || refs.orderVersion != AutomaticOrderVersion || len(refs.items) != 2 ||
		refs.semanticProvenance == nil || refs.semanticProvenance.QueryVectorSHA256 != w.SemanticProvenance.QueryVectorSHA256 ||
		!refs.semanticApproximate || refs.structuredStatus != "ok" || refs.semanticStatus != "ok" {
		t.Fatal("missing private ordered references", refs, err)
	}
	for index, ref := range refs.items {
		if ref.documentID != w.Items[index].Candidate.DocumentID || !ref.documentRevision.Equal(w.Items[index].Candidate.DocumentUpdatedAt) || ref.metadataDigest != w.Items[index].Candidate.metadataDigest || ref.metadataDigest == ([32]byte{}) || ref.bestSegmentID != w.Items[index].Candidate.BestSegmentID || ref.excerptStatus != w.Items[index].ExcerptStatus || ref.classifiedSource != w.Items[index].classifiedSource {
			t.Fatal("reference changed checked order or best segment", refs)
		}
	}
	// No raw title, query, snippet, Person alias, page or provider text is
	// copied into this private reference. It cannot be JSON-serialized as cards.
	before := fmt.Sprint(refs)
	w.SemanticProvenance.ModelVersion = "mutated after reference creation"
	if refs.semanticProvenance.ModelVersion == w.SemanticProvenance.ModelVersion {
		t.Fatal("reference borrowed mutable model-profile state")
	}
	w.Items[1].Excerpt.Snippet = "private snippet that must not enter a window reference"
	w.Items[1].Excerpt.Pages = []int{999}
	if after := fmt.Sprint(refs); after != before || strings.Contains(after, "private snippet") || strings.Contains(after, "[999]") {
		t.Fatal("window reference borrowed text or page slices", after)
	}
	encoded, err := json.Marshal(refs)
	if err != nil || string(encoded) != "{}" {
		t.Fatal("private references serialized as a public response", string(encoded), err)
	}
	w.EffectiveCriteria[0].Kind = "author"
	if scoped, err := referencesForAutomaticWindow(w); err != nil || !scoped.personDependent {
		t.Fatal("Person-dependent ranking flag was lost", scoped, err)
	}
	w.EffectiveCriteria[0].Kind = "theme"
	if scoped, err := referencesForAutomaticWindow(w); err != nil || !scoped.taxonomyDependent {
		t.Fatal("taxonomy-dependent ranking flag was lost", scoped, err)
	}
	w.Items[0].classifiedSource.classificationRunID = uuid.Nil
	if forged, err := referencesForAutomaticWindow(w); !errors.Is(err, ErrStructuredEvidenceChanged) || len(forged.items) != 0 {
		t.Fatal("missing selected classification revision entered a window", forged, err)
	}
	w.Items[0].classifiedSource = refs.items[0].classifiedSource
	w.Items[1].Excerpt.SegmentID = uuid.New()
	if forged, err := referencesForAutomaticWindow(w); !errors.Is(err, ErrStructuredEvidenceChanged) || len(forged.items) != 0 {
		t.Fatal("mismatched excerpt and best segment became a window reference", forged, err)
	}
}
func TestAutomaticPrivateWindowReferencesRejectMissingProfileAndKeepCap(t *testing.T) {
	stores, plan, _, _, _, ann := automaticTopicFixture()
	ann.window.Limited = true
	w, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := referencesForAutomaticWindow(w)
	if err != nil || !refs.candidateLimited || !refs.semanticApproximate || refs.semanticProvenance == nil {
		t.Fatal("bounded ANN state was dropped from private reference", refs, err)
	}
	w.SemanticProvenance = nil
	if _, err := referencesForAutomaticWindow(w); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("successful ANN source lost its exact profile", err)
	}
}

func TestAutomaticPrivateWindowReferencesRejectMisalignedOrDuplicateDocuments(t *testing.T) {
	stores, plan, _, _, _, _ := automaticTopicFixture()
	w, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil {
		t.Fatal(err)
	}
	w.DocumentCriteria[0].DocumentID = uuid.New()
	if _, err = referencesForAutomaticWindow(w); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("misaligned document check accepted", err)
	}
	w.DocumentCriteria[0].DocumentID = w.Items[0].Candidate.DocumentID
	w.Items[1].Candidate.DocumentID = w.Items[0].Candidate.DocumentID
	if _, err = referencesForAutomaticWindow(w); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("duplicate document accepted in window", err)
	}
}
