package discovery

import (
	"context"
	"reflect"

	"github.com/google/uuid"
)

// AutomaticWindowSource can rebuild a bounded internal window from the same
// API-owned plan. It must not reuse a cached result or skip its permission,
// alias, classification, embedding and excerpt rechecks.
type AutomaticWindowSource interface {
	Load(context.Context, uuid.UUID, AutomaticCriteriaPlan) (AutomaticTopicWindow, error)
}

// AutomaticPreparedDelivery is an INTERNAL fresh handoff, not an HTTP response,
// score, cursor, saved snapshot or atomic authorization guarantee. It contains
// no raw provider failure. A caller cannot disclose it as a public result:
// response-time authorization must be implemented against a consistent view.
type AutomaticPreparedDelivery struct {
	window AutomaticTopicWindow // never JSON-serialize the private scope or raw excerpts
}

// PrepareAutomaticDelivery repeats bounded retrieval and all current checks
// immediately before an internal handoff. Any change in candidates, source
// state, private scope, segment, snippet, page or per-document explanation
// aborts the WHOLE handoff, rather than silently reranking an older result.
// This intentionally reuses a query-only embedding call. It must never be used
// as a cursor read or mistaken for an atomic HTTP response-time boundary.
func PrepareAutomaticDelivery(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, earlier AutomaticTopicWindow, source AutomaticWindowSource) (AutomaticPreparedDelivery, error) {
	if user == uuid.Nil || source == nil || earlier.owner != user || len(earlier.Items) > MaxStructuredDocuments {
		return AutomaticPreparedDelivery{}, ErrInvalidCandidate
	}
	current, err := source.Load(ctx, user, plan)
	if err != nil {
		return AutomaticPreparedDelivery{}, err
	}
	if len(current.Items) > MaxStructuredDocuments {
		return AutomaticPreparedDelivery{}, ErrStructuredEvidenceChanged
	}
	// Infrastructure causes are internal classification data, not part of the
	// checked disclosure shape; changed source statuses are compared below.
	earlier.structuredCause, earlier.semanticCause = nil, nil
	currentShape := current
	currentShape.structuredCause, currentShape.semanticCause = nil, nil
	if !reflect.DeepEqual(earlier, currentShape) {
		return AutomaticPreparedDelivery{}, ErrStructuredEvidenceChanged
	}
	return AutomaticPreparedDelivery{window: current}, nil
}
