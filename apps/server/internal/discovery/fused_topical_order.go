package discovery

import (
	"sort"

	"github.com/google/uuid"
)

// FusedTopicalCandidate is an INTERNAL ordering diagnostic for one checked
// candidate window. It is not a relevance percentage, final author/date rank,
// search result or authorization to disclose document or Person fields.
type FusedTopicalCandidate struct {
	DocumentID           uuid.UUID
	BestSegmentID        uuid.UUID // nil on metadata-only candidates
	TopicTier            string    // exact, adjacent, semantic_candidate, unsupported
	TopicReasonCode      string    // Go-owned; never model-provided prose
	ExactCategories      int       // at most emotion + theme from the SAME segment
	AdjacentCategories   int
	ClassificationStatus string // matched, not_matched, unknown, unavailable, not_checked, not_requested
	StructuredSelected   bool
	ANNSelected          bool
	CandidateLimited     bool // a cap/preview is never evidence of nonmatching
}

// OrderFusedTopicalCandidates orders only what current checked segment
// classifications can establish: verified exact categories before adjacent
// support, then uncalibrated semantic candidates, then unsupported documents.
// No segment, Person or lane count is additive; source candidate order breaks
// ties. Author/mention preferences, dates, semantic percentages and final
// response-time authorization are deliberately NOT decided here.
func OrderFusedTopicalCandidates(q StructuredWindowRequest, w StructuredWindow,
	fused FusedCandidateEvidence, groups []PassageOverlapGroup) ([]FusedTopicalCandidate, error) {
	best, err := SelectFusedBestPassages(q, w, fused, groups)
	if err != nil {
		return nil, err
	}
	statuses := map[uuid.UUID]string{}
	if q.Taxonomy != nil && !w.ClassificationUnavailable {
		for _, item := range w.Classification {
			if item.DocumentID == uuid.Nil || statuses[item.DocumentID] != "" {
				return nil, ErrStructuredEvidenceChanged
			}
			statuses[item.DocumentID] = item.Status
		}
	}
	previewLimited := map[uuid.UUID]bool{}
	for _, doc := range w.Passages {
		previewLimited[doc.DocumentID] = doc.Limited
	}
	out := make([]FusedTopicalCandidate, 0, len(best))
	for index, selected := range best {
		candidate := fused.Candidates.Documents[index]
		if !candidate.Structured && !candidate.ANN || candidate.ANN && len(candidate.ANNReferences) == 0 ||
			!candidate.ANN && len(candidate.ANNReferences) != 0 {
			return nil, ErrStructuredEvidenceChanged
		}
		item := FusedTopicalCandidate{DocumentID: selected.DocumentID, BestSegmentID: selected.SegmentID,
			TopicTier: selected.TopicTier, ExactCategories: selected.ExactCategories, AdjacentCategories: selected.AdjacentCategories,
			StructuredSelected: candidate.Structured, ANNSelected: candidate.ANN,
			CandidateLimited: fused.Candidates.Limited || fused.Candidates.StructuredLimited || fused.Candidates.ANNLimited || w.CandidateLimited || candidate.ANNPassagesLimited || previewLimited[selected.DocumentID]}
		switch selected.TopicTier {
		case "exact":
			item.TopicReasonCode = "single_segment_exact_classification"
		case "adjacent":
			item.TopicReasonCode = "single_segment_adjacent_classification"
		case "semantic_candidate":
			item.TopicReasonCode = "uncalibrated_semantic_candidate"
		default:
			item.TopicReasonCode = "no_verified_topical_passage"
		}
		switch {
		case q.Taxonomy == nil:
			item.ClassificationStatus = "not_requested"
		case w.ClassificationUnavailable:
			item.ClassificationStatus = "unavailable"
		case statuses[selected.DocumentID] != "":
			item.ClassificationStatus = statuses[selected.DocumentID]
		default:
			item.ClassificationStatus = "not_checked" // outside bounded structured window, NOT a nonmatch
		}
		out = append(out, item)
	}
	tier := func(s string) int {
		switch s {
		case "exact":
			return 3
		case "adjacent":
			return 2
		case "semantic_candidate":
			return 1
		}
		return 0
	}
	// Stable sorting retains the permission-checked source candidate order on
	// complete topical ties. It is not a cursor or a total-recall guarantee.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if tier(a.TopicTier) != tier(b.TopicTier) {
			return tier(a.TopicTier) > tier(b.TopicTier)
		}
		if a.ExactCategories != b.ExactCategories {
			return a.ExactCategories > b.ExactCategories
		}
		if a.AdjacentCategories != b.AdjacentCategories {
			return a.AdjacentCategories > b.AdjacentCategories
		}
		return false
	})
	return out, nil
}
