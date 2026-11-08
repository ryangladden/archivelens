package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fusedEvidenceStub struct {
	missing bool
	calls   int
}

func (s *fusedEvidenceStub) LoadStructuredEvidence(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]StructuredEvidence, error) {
	s.calls++
	result := []StructuredEvidence{}
	for i, id := range ids {
		if s.missing && i == len(ids)-1 {
			continue
		}
		result = append(result, StructuredEvidence{DocumentID: id})
	}
	return result, nil
}

func TestFusedCandidateRechecksEveryDocumentAndANNRevision(t *testing.T) {
	user := uuid.New()
	structured, semantic := uuid.New(), uuid.New()
	segment := fakeANNCandidate(semantic)
	ann := &ANNWindow{Segments: []ANNCandidate{segment}}
	fusion, err := ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{Structured: CandidateSelection[uuid.UUID]{Items: []uuid.UUID{structured}}, StructuredRequested: true, ANNRequested: true, ANN: ann})
	if err != nil {
		t.Fatal(err)
	}
	evidence := &fusedEvidenceStub{}
	store := &annSourceStub{window: *ann}
	stores := DiscoveryFusionStores{Evidence: evidence, Revalidator: windowRecheckStub{}, ANN: store}
	q := &ANNQuery{Embedding: testANNEmbedding(768)}
	result, err := stores.RecheckFusedCandidates(context.Background(), user, fusion, q)
	if err != nil || len(result.Documents) != 2 || result.Documents[0].DocumentID != structured ||
		result.Documents[1].DocumentID != semantic || evidence.calls != 1 || !store.called || store.user != user {
		t.Fatalf("fused IDs or ANN revision were not independently checked: %+v %v", result, err)
	}
	fusion.Documents[1].ANNReferences[0].Cosine = 0.4
	if result.Candidates.Documents[1].ANNReferences[0].Cosine != segment.Cosine {
		t.Fatal("checked fusion retained a mutable caller-owned ANN reference")
	}
	fusion.Documents[1].ANNReferences[0].Cosine = segment.Cosine
	evidence.missing = true
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("revoked second document escaped fusion", err)
	}
	evidence.missing = false
	store.window.Segments[0].EmbeddingID = uuid.New()
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("embedding changed under document without a content revision", err)
	}
	store.window.Segments[0] = segment
	stores.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("document/Person changed after ANN recheck", err)
	}
	stores.Revalidator = windowRecheckStub{}
	store.err = ErrANNUnavailable
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrANNUnavailable) {
		t.Fatal("failed ANN recheck turned into an empty result", err)
	}
}

func TestEmptyApproximateANNCanCoexistWithStructuredEvidenceButCannotChangeSilently(t *testing.T) {
	user, doc := uuid.New(), uuid.New()
	fusion, err := ShapeDiscoveryCandidateFusion(DiscoveryFusionInput{StructuredRequested: true, Structured: CandidateSelection[uuid.UUID]{Items: []uuid.UUID{doc}},
		ANNRequested: true, ANN: &ANNWindow{}})
	if err != nil || len(fusion.Documents) != 1 || fusion.Documents[0].ANN {
		t.Fatal("empty ANN displaced structured candidate", fusion, err)
	}
	ann := &annSourceStub{window: ANNWindow{}}
	stores := DiscoveryFusionStores{Evidence: &fusedEvidenceStub{}, Revalidator: windowRecheckStub{}, ANN: ann}
	q := &ANNQuery{Embedding: testANNEmbedding(768)}
	got, err := stores.RecheckFusedCandidates(context.Background(), user, fusion, q)
	if err != nil || len(got.Documents) != 1 || got.Documents[0].DocumentID != doc || !ann.called {
		t.Fatal("empty approximate ANN incorrectly suppressed checked structured evidence", got, err)
	}
	ann.window = ANNWindow{Segments: []ANNCandidate{fakeANNCandidate(uuid.New())}}
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("new ANN candidate was silently ignored after an empty window", err)
	}
	ann.window = ANNWindow{Limited: true}
	if _, err = stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("changed ANN cap state was silently ignored", err)
	}
}

func TestFusedCandidateRecheckRejectsForgedCrossDocumentANNReference(t *testing.T) {
	user, doc, other := uuid.New(), uuid.New(), uuid.New()
	segment := fakeANNCandidate(doc)
	fusion := DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{{DocumentID: doc, ANN: true, ANNReferences: []ANNCandidate{segment}}}}
	q := &ANNQuery{Embedding: testANNEmbedding(768)}
	stores := DiscoveryFusionStores{Evidence: &fusedEvidenceStub{}, Revalidator: windowRecheckStub{}, ANN: &annSourceStub{window: ANNWindow{Segments: []ANNCandidate{segment}}}}
	fusion.Documents[0].ANNReferences[0].DocumentID = other
	if _, err := stores.RecheckFusedCandidates(context.Background(), user, fusion, q); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("cross-document ANN evidence accepted", err)
	}
	fusion.Documents[0].ANNReferences[0].DocumentID = doc
	if _, err := stores.RecheckFusedCandidates(context.Background(), user, fusion, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unverified ANN was accepted without a profile", err)
	}
}
