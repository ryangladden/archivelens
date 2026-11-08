package discovery

import (
	"context"

	"github.com/google/uuid"
)

// Use the versioned Discovery result-contract bound, not an independent size.
const MaxAutomaticFirstPageSize = MaxResultPageSize

// AutomaticFirstPage is an INTERNAL, unexported-field bounded slice, not a
// serializable HTTP result, cursor, total, or authorization to read page two.
// The remaining indicator means ONLY that this checked candidate window has
// more items; it cannot say anything about the full archive or approximate ANN.
type AutomaticFirstPage struct {
	items               []FusedBestExcerpt
	checks              []AutomaticDocumentCriteria
	nextConsumed        int // private ordinal in the SAME unchanged bounded window; not a cursor
	moreInBoundedWindow bool
	candidateLimited    bool
	semanticApproximate bool
	structuredStatus    string
	semanticStatus      string
}

// PrepareAutomaticFirstPage rechecks the WHOLE bounded result before slicing.
// Neither this nor the private ordinal slicer exposes a second-page token:
// public pages require a user-owned persisted window and transaction-bound
// current permission checks, neither of which exists here.
func PrepareAutomaticFirstPage(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, earlier AutomaticTopicWindow,
	source AutomaticWindowSource, limit int) (AutomaticFirstPage, error) {
	return prepareAutomaticBoundedSlice(ctx, user, plan, earlier, source, 0, limit)
}

// prepareAutomaticBoundedSlice tests a consumed ordinal ONLY against an
// unchanged, fully rebuilt internal window. A changed/revoked earlier position
// invalidates the whole slice instead of being skipped or silently reranked.
// It is deliberately unexported and must never be wired to an HTTP offset.
func prepareAutomaticBoundedSlice(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, earlier AutomaticTopicWindow,
	source AutomaticWindowSource, consumed, limit int) (AutomaticFirstPage, error) {
	if limit == 0 {
		limit = MaxAutomaticFirstPageSize
	}
	if limit < 1 || limit > MaxAutomaticFirstPageSize || consumed < 0 || consumed > len(earlier.Items) {
		return AutomaticFirstPage{}, ErrInvalidCandidate
	}
	delivered, err := PrepareAutomaticDelivery(ctx, user, plan, earlier, source)
	if err != nil {
		return AutomaticFirstPage{}, err
	}
	window := delivered.window
	if len(window.DocumentCriteria) != len(window.Items) {
		return AutomaticFirstPage{}, ErrStructuredEvidenceChanged
	}
	limited := window.StructuredLimited || window.ANNLimited
	for index, item := range window.Items {
		limited = limited || item.Candidate.CandidateLimited // includes per-document passage preview caps
		if window.DocumentCriteria[index].DocumentID != item.Candidate.DocumentID {
			return AutomaticFirstPage{}, ErrStructuredEvidenceChanged
		}
	}
	end := len(window.Items)
	if end-consumed > limit {
		end = consumed + limit
	}
	return AutomaticFirstPage{items: append([]FusedBestExcerpt(nil), window.Items[consumed:end]...),
		checks:       append([]AutomaticDocumentCriteria(nil), window.DocumentCriteria[consumed:end]...),
		nextConsumed: end, moreInBoundedWindow: len(window.Items) > end, candidateLimited: limited,
		semanticApproximate: window.SemanticApproximate, structuredStatus: window.StructuredStatus, semanticStatus: window.SemanticStatus}, nil
}
