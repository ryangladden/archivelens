package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type queryEmbeddingStub struct {
	calls     int
	query     string
	embedding documents.QueryEmbedding
	err       error
}

func (s *queryEmbeddingStub) EmbedQuery(_ context.Context, text string) (documents.QueryEmbedding, error) {
	s.calls++
	s.query = text
	return s.embedding, s.err
}

type annSourceStub struct {
	user   uuid.UUID
	q      ANNQuery
	called bool
	window ANNWindow
	err    error
}

func (s *annSourceStub) FindANN(_ context.Context, user uuid.UUID, q ANNQuery) (ANNWindow, error) {
	s.called = true
	s.user = user
	s.q = q
	return s.window, s.err
}

func TestANNHandoffSendsOnlySemanticQueryAndPreservesFailures(t *testing.T) {
	user := uuid.New()
	before := "1970"
	plan := AutomaticCriteriaPlan{Query: "letters from my private grandpa about the family move", SemanticQuery: "family move",
		People:   []AutomaticPersonCriterion{{Name: "private grandpa", NamePeople: []ScopedPerson{{ID: uuid.New(), Name: "Private Name"}}}},
		Unserved: []string{"semantic_lane_unavailable"}, Date: &DateIntent{Before: &before}}
	embed := &queryEmbeddingStub{embedding: testANNEmbedding(768)}
	source := &annSourceStub{window: ANNWindow{Segments: []ANNCandidate{{DocumentID: uuid.New(), SegmentID: uuid.New()}}}}
	got, query, err := RetrieveDiscoveryANN(context.Background(), user, plan, embed, source)
	if err != nil || len(got.Segments) != 1 || embed.query != "family move" || !source.called || source.user != user ||
		source.q.Embedding.ModelVersion != "digest" || source.q.Date != plan.Date || query.Embedding.ModelVersion != source.q.Embedding.ModelVersion || query.Date != plan.Date {
		t.Fatalf("private Person/query reached embedder or profile/date lost: %+v %+v %v", embed, source, err)
	}
	embed.err = errors.New("private dependency detail")
	source.called = false
	if _, _, err = RetrieveDiscoveryANN(context.Background(), user, plan, embed, source); !errors.Is(err, ErrANNUnavailable) || source.called {
		t.Fatal("provider failure silently became empty semantic evidence", err)
	}
	embed.err = nil
	embed.embedding.Metric = "dot"
	if _, _, err = RetrieveDiscoveryANN(context.Background(), user, plan, embed, source); !errors.Is(err, ErrANNUnavailable) || source.called {
		t.Fatal("incompatible worker profile reached SQL", err)
	}
	embed.embedding = testANNEmbedding(768)
	source.err = errors.New("private database error")
	if _, _, err = RetrieveDiscoveryANN(context.Background(), user, plan, embed, source); !errors.Is(err, ErrANNUnavailable) {
		t.Fatal("ANN store failure hidden as no results", err)
	}
	source.err = nil
	plan.ScopeLimited = true
	if _, _, err = RetrieveDiscoveryANN(context.Background(), user, plan, embed, source); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("incomplete Person scope used as a full plan", err)
	}
}
