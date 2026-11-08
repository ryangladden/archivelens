package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticInternalDeliveryRebuildsCurrentExcerptsButDoesNotSerializeAsResponse(t *testing.T) {
	stores, plan, _, _, embed, _ := automaticTopicFixture()
	user := uuid.New()
	first, err := stores.Load(context.Background(), user, plan)
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := PrepareAutomaticDelivery(context.Background(), user, plan, first, stores)
	if err != nil || len(delivered.window.Items) != 2 || embed.calls != 2 ||
		len(delivered.window.DocumentCriteria) != 2 || delivered.window.Items[1].ExcerptStatus != "checked_ann" {
		t.Fatal("internal delivery did not refresh the checked window", delivered, err)
	}
	encoded, err := json.Marshal(delivered)
	if err != nil || string(encoded) != "{}" {
		t.Fatal("internal delivery could be serialized as a public result", string(encoded), err)
	}
	if _, err = PrepareAutomaticDelivery(context.Background(), uuid.Nil, plan, first, stores); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("nil user passed internal delivery", err)
	}
	if _, err = PrepareAutomaticDelivery(context.Background(), user, plan, first, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("missing current source passed internal delivery", err)
	}
}
func TestAutomaticInternalDeliveryWithholdsEverythingOnMidReadRevocation(t *testing.T) {
	stores, plan, _, _, _, _ := automaticTopicFixture()
	user := uuid.New()
	first, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(first.Items) != 2 {
		t.Fatal("missing prior checked document", first, err)
	}
	// The revocation arrives after the first current permission check, while
	// the other source is still reading the bounded window.
	stores.Structured.Revalidator = &windowDelayedRecheck{}
	withheld, err := PrepareAutomaticDelivery(context.Background(), user, plan, first, stores)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.window.Items) != 0 || len(withheld.window.DocumentCriteria) != 0 {
		t.Fatal("mid-read permission change leaked the earlier card", withheld, err)
	}
	stores.Structured.Revalidator = windowRecheckStub{}
	// The ANN text source is revoked between its first and second current
	// excerpt/page read; no other checked document may escape on its own.
	stores.ANNText = &checkedANNTextStub{revoked: true}
	withheld, err = PrepareAutomaticDelivery(context.Background(), user, plan, first, stores)
	if !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.window.Items) != 0 {
		t.Fatal("mid-read cited passage revocation leaked another document", withheld, err)
	}
}

func TestAutomaticInternalDeliveryFailsClosedOnRevisionSourceAndPageChanges(t *testing.T) {
	stores, plan, _, _, _, ann := automaticTopicFixture()
	user := uuid.New()
	first, err := stores.Load(context.Background(), user, plan)
	if err != nil {
		t.Fatal(err)
	}
	assertChanged := func(name string, source AutomaticTopicStores) {
		t.Helper()
		delivered, err := PrepareAutomaticDelivery(context.Background(), user, plan, first, source)
		if !errors.Is(err, ErrStructuredEvidenceChanged) || len(delivered.window.Items) != 0 || len(delivered.window.DocumentCriteria) != 0 {
			t.Fatal(name, "old disclosure survived a changed source", delivered, err)
		}
	}
	ann.window.Limited = true
	assertChanged("ANN cap", stores)
	ann.window.Limited = false
	stores.ANNText.(*checkedANNTextStub).changed = true
	assertChanged("ANN excerpt text and pages", stores)
	stores.ANNText.(*checkedANNTextStub).changed = false
	stores.Structured.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	assertChanged("document revision or permission", stores)
	stores.Structured.Revalidator = windowRecheckStub{}
	embed := stores.Embedder.(*queryEmbeddingStub)
	embed.embedding.ModelVersion = "new-profile"
	assertChanged("embedding profile", stores)
	embed.embedding.ModelVersion = "digest"
	embed.embedding.Embedding[0] = 0.75
	assertChanged("query vector with identical ANN references", stores)
	embed.embedding.Embedding[0] = 1
	embed.err = ErrANNUnavailable
	assertChanged("semantic source failure", stores)
}
