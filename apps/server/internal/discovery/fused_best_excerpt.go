package discovery

import (
	"context"

	"github.com/google/uuid"
)

// FusedBestExcerpt is an INTERNAL handoff, not a public result or response-time
// permission grant. Only a current, independently rechecked classified best
// segment can supply text/pages here. ANN-only passages need a separate
// permission/profile/revision-checked excerpt path; none is inferred.
type FusedBestExcerpt struct {
	Candidate     FusedTopicalCandidate
	Excerpt       *StructuredPassageText // nil for metadata-only and ANN-only candidates
	ExcerptStatus string                 // checked_classification, metadata_only, ann_excerpt_unavailable
}

// PrepareFusedBestClassifiedExcerpts reuses the existing Phase 2 delivery
// rechecks (document/Person/alias, classification and cited excerpt/page
// rereads) before selecting the exact best segment. It never borrows a nearby
// overlap member's snippet or a document-level matched label. On any changed
// evidence it returns no partial result. Future HTTP delivery must reauthorize
// this output and ANN references again at the response boundary.
func (s StructuredWindowStores) PrepareFusedBestClassifiedExcerpts(ctx context.Context, user uuid.UUID, q StructuredWindowRequest,
	w StructuredWindow, fused FusedCandidateEvidence, groups []PassageOverlapGroup) ([]FusedBestExcerpt, error) {
	if user == uuid.Nil {
		return nil, ErrInvalidCandidate
	}
	ordered, err := OrderFusedTopicalCandidates(q, w, fused, groups)
	if err != nil {
		return nil, err
	}
	prepared := StructuredPreparedDelivery{}
	if q.Metadata != nil || q.Taxonomy != nil {
		prepared, err = s.PrepareStructuredDelivery(ctx, user, q, w)
		if err != nil {
			return nil, err
		}
		if len(prepared.Documents) != len(w.Evidence) {
			return nil, ErrStructuredEvidenceChanged
		}
	}
	byDoc := map[uuid.UUID]StructuredPreparedDocument{}
	for _, doc := range prepared.Documents {
		if doc.DocumentID == uuid.Nil || byDoc[doc.DocumentID].DocumentID != uuid.Nil {
			return nil, ErrStructuredEvidenceChanged
		}
		byDoc[doc.DocumentID] = doc
	}
	out := make([]FusedBestExcerpt, 0, len(ordered))
	for _, candidate := range ordered {
		item := FusedBestExcerpt{Candidate: candidate}
		if candidate.BestSegmentID == uuid.Nil {
			item.ExcerptStatus = "metadata_only"
		} else {
			item.ExcerptStatus = "ann_excerpt_unavailable"
		}
		if doc, ok := byDoc[candidate.DocumentID]; ok {
			for _, text := range doc.Passages {
				if text.SegmentID == candidate.BestSegmentID {
					copyText := text
					copyText.Pages = append([]int(nil), text.Pages...)
					item.Excerpt = &copyText
					item.ExcerptStatus = "checked_classification"
					break
				}
			}
		}
		if (candidate.TopicTier == "exact" || candidate.TopicTier == "adjacent") && item.Excerpt == nil {
			return nil, ErrStructuredEvidenceChanged
		}
		out = append(out, item)
	}
	return out, nil
}
