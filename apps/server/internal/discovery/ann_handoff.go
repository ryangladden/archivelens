package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

// RetrieveDiscoveryANN is an internal, independent semantic handoff. Only the
// residual query text goes to the authenticated worker embedder: never archive
// documents, private aliases, Person candidates, relationship choices or
// document IDs. Failure cannot silently become an empty structured result.
// This does not fuse/rank evidence or authorize an HTTP search response.
// Return the same validated profile/vector for all later source rechecks;
// embedding twice may change the selected segment and contact a provider twice.
func RetrieveDiscoveryANN(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan,
	embedder documents.QueryEmbedder, source ANNCandidateStore) (ANNWindow, ANNQuery, error) {
	if user == uuid.Nil || embedder == nil || source == nil || !validText(plan.SemanticQuery, 200) || plan.SemanticQuery == "" ||
		plan.ScopeLimited || !hasUnservedCode(plan.Unserved, "semantic_lane_unavailable") {
		return ANNWindow{}, ANNQuery{}, ErrInvalidCandidate
	}
	embedding, err := embedder.EmbedQuery(ctx, plan.SemanticQuery)
	if err != nil {
		return ANNWindow{}, ANNQuery{}, errors.Join(ErrANNUnavailable, err)
	}
	query := ANNQuery{Embedding: embedding, Date: plan.Date}
	if err = query.validate(); err != nil {
		return ANNWindow{}, ANNQuery{}, ErrANNUnavailable
	}
	window, err := source.FindANN(ctx, user, query)
	if err != nil {
		return ANNWindow{}, ANNQuery{}, errors.Join(ErrANNUnavailable, err)
	}
	if len(window.Segments) > MaxANNCandidateSegments {
		return ANNWindow{}, ANNQuery{}, ErrANNUnavailable
	}
	return window, query, nil
}

func hasUnservedCode(codes []string, code string) bool {
	for _, item := range codes {
		if item == code {
			return true
		}
	}
	return false
}
