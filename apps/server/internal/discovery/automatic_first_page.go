package discovery

import (
	"context"

	"github.com/google/uuid"
)

const MaxAutomaticFirstPageSize = 20

// AutomaticFirstPage is an INTERNAL, unexported-field bounded slice, not a
// serializable HTTP result, cursor, total, or authorization to read page two.
// The remaining indicator means ONLY that this checked candidate window has
// more items; it cannot say anything about the full archive or approximate ANN.
type AutomaticFirstPage struct {
	items               []FusedBestExcerpt
	checks              []AutomaticDocumentCriteria
	moreInBoundedWindow bool
	candidateLimited    bool
	semanticApproximate bool
	structuredStatus    string
	semanticStatus      string
}

// PrepareAutomaticFirstPage rechecks the WHOLE bounded result before slicing.
// It does not accept an offset or expose a second-page token: page two needs a
// user-owned persisted window, stable revisions and a transaction-bound current
// permission check, none of which exist in this internal helper.
func PrepareAutomaticFirstPage(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan, earlier AutomaticTopicWindow,
	source AutomaticWindowSource, limit int) (AutomaticFirstPage, error) {
	if limit == 0 {
		limit = MaxAutomaticFirstPageSize
	}
	if limit < 1 || limit > MaxAutomaticFirstPageSize {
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
	for _, item := range window.Items {
		limited = limited || item.Candidate.CandidateLimited // includes per-document passage preview caps
	}
	end := len(window.Items)
	if end > limit {
		end = limit
	}
	for index := 0; index < end; index++ {
		if window.DocumentCriteria[index].DocumentID != window.Items[index].Candidate.DocumentID {
			return AutomaticFirstPage{}, ErrStructuredEvidenceChanged
		}
	}
	return AutomaticFirstPage{items: append([]FusedBestExcerpt(nil), window.Items[:end]...),
		checks:              append([]AutomaticDocumentCriteria(nil), window.DocumentCriteria[:end]...),
		moreInBoundedWindow: len(window.Items) > end, candidateLimited: limited,
		semanticApproximate: window.SemanticApproximate, structuredStatus: window.StructuredStatus, semanticStatus: window.SemanticStatus}, nil
}
