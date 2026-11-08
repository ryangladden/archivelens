package discovery

import (
	"context"
	"reflect"

	"github.com/google/uuid"
)

// FusedBestPassage is an INTERNAL per-document choice, not a calibrated score,
// complete ranking, public result card or delivery authorization. Raw ANN
// similarity is used only to break ties within this one checked query profile
// and is never returned as a percentage. Other passages and unverified intent
// remain available to the later result assembler.
type FusedBestPassage struct {
	DocumentID         uuid.UUID
	SegmentID          uuid.UUID // nil for metadata-only candidates
	GroupIndex         int       // -1 for metadata-only; index in checked groups
	TopicTier          string    // exact, adjacent, semantic_candidate, unsupported
	ExactCategories    int       // emotion and/or theme on ONE segment, not across its overlap group
	AdjacentCategories int
}

// SelectFusedBestPassages selects the strongest single segment for each
// selected document. Classification evidence MUST be validated against the
// complete current per-label run, and every input group MUST correspond to
// the current authorized span reader. This checks their internal agreement;
// it does not reauthorize them at an HTTP response boundary.
func SelectFusedBestPassages(q StructuredWindowRequest, w StructuredWindow,
	fused FusedCandidateEvidence, groups []PassageOverlapGroup) ([]FusedBestPassage, error) {
	if q.Metadata == nil && q.Taxonomy == nil {
		if len(w.Evidence) != 0 || len(w.Passages) != 0 || len(w.Criteria) != 0 || len(w.Classification) != 0 ||
			len(w.MetadataCriteria) != 0 || w.CandidateLimited || w.MetadataUnavailable || w.ClassificationUnavailable {
			return nil, ErrStructuredEvidenceChanged
		}
	} else if _, err := ExplainStructuredWindow(q, w); err != nil {
		return nil, err
	}
	refs, err := ReferencesForFusedPassages(fused, w)
	if err != nil {
		return nil, err
	}
	if len(groups) > MaxFusedSpanRangeReferences {
		return nil, ErrInvalidCandidate
	}
	read := make([]CurrentSegmentSpanRange, 0, len(refs))
	for _, group := range groups {
		if group.DocumentID == uuid.Nil || group.SegmentationRunID == uuid.Nil || len(group.Members) == 0 {
			return nil, ErrStructuredEvidenceChanged
		}
		for _, member := range group.Members {
			if member.DocumentID != group.DocumentID || member.SegmentationRunID != group.SegmentationRunID || len(read) == len(refs) {
				return nil, ErrStructuredEvidenceChanged
			}
			read = append(read, member)
		}
	}
	if len(refs) > 0 {
		checked, err := GroupCurrentPassageRanges(refs, read)
		if err != nil || !reflect.DeepEqual(checked, groups) {
			return nil, ErrStructuredEvidenceChanged
		}
	} else if len(groups) != 0 {
		return nil, ErrStructuredEvidenceChanged
	}
	type mapping struct{ exact, adjacent bool }
	labels := map[classificationCriterionKey]mapping{}
	if q.Taxonomy != nil {
		mappings := q.Taxonomy.Mappings
		if len(mappings) == 0 {
			for _, label := range q.Taxonomy.Emotions {
				mappings = append(mappings, StructuredTaxonomyMapping{Criterion: ScoreEmotion, Label: label, Match: "exact"})
			}
			for _, label := range q.Taxonomy.Themes {
				mappings = append(mappings, StructuredTaxonomyMapping{Criterion: ScoreTheme, Label: label, Match: "exact"})
			}
		}
		for _, m := range mappings {
			key := classificationCriterionKey{Criterion: m.Criterion, Label: m.Label}
			value := labels[key]
			if m.Match == "exact" {
				value.exact = true
			} else {
				value.adjacent = true
			}
			labels[key] = value
		}
	}
	classified := map[uuid.UUID]ClassifiedSegment{}
	for _, doc := range w.Passages {
		for _, segment := range doc.Segments {
			if classified[segment.SegmentID].SegmentID != uuid.Nil {
				return nil, ErrStructuredEvidenceChanged
			}
			classified[segment.SegmentID] = segment
		}
	}
	ann := map[uuid.UUID]ANNCandidate{}
	for _, doc := range fused.Candidates.Documents {
		for _, segment := range doc.ANNReferences {
			if ann[segment.SegmentID].SegmentID != uuid.Nil {
				return nil, ErrStructuredEvidenceChanged
			}
			ann[segment.SegmentID] = segment
		}
	}
	type passageChoice struct {
		FusedBestPassage
		cosine float64
		hasANN bool
	}
	choiceFor := func(member CurrentSegmentSpanRange, index int) passageChoice {
		chosen := passageChoice{FusedBestPassage: FusedBestPassage{DocumentID: member.DocumentID, SegmentID: member.SegmentID, GroupIndex: index, TopicTier: "unsupported"}}
		if segment, ok := classified[member.SegmentID]; ok {
			exact, adjacent := map[ScoreCriterion]bool{}, map[ScoreCriterion]bool{}
			for _, item := range []struct {
				criterion ScoreCriterion
				values    []string
			}{
				{ScoreEmotion, segment.Emotions}, {ScoreTheme, segment.Themes},
			} {
				for _, label := range item.values {
					match := labels[classificationCriterionKey{Criterion: item.criterion, Label: label}]
					if match.exact {
						exact[item.criterion] = true
					} else if match.adjacent {
						adjacent[item.criterion] = true
					}
				}
			}
			chosen.ExactCategories = len(exact)
			chosen.AdjacentCategories = len(adjacent)
		}
		if source, ok := ann[member.SegmentID]; ok {
			chosen.hasANN = true
			chosen.cosine = source.Cosine
		}
		switch {
		case chosen.ExactCategories > 0:
			chosen.TopicTier = "exact"
		case chosen.AdjacentCategories > 0:
			chosen.TopicTier = "adjacent"
		case chosen.hasANN:
			chosen.TopicTier = "semantic_candidate"
		}
		return chosen
	}
	better := func(a, b passageChoice) bool {
		weight := func(tier string) int {
			switch tier {
			case "exact":
				return 3
			case "adjacent":
				return 2
			case "semantic_candidate":
				return 1
			}
			return 0
		}
		if weight(a.TopicTier) != weight(b.TopicTier) {
			return weight(a.TopicTier) > weight(b.TopicTier)
		}
		if a.ExactCategories != b.ExactCategories {
			return a.ExactCategories > b.ExactCategories
		}
		if a.AdjacentCategories != b.AdjacentCategories {
			return a.AdjacentCategories > b.AdjacentCategories
		}
		if a.hasANN && b.hasANN && a.cosine != b.cosine {
			return a.cosine > b.cosine
		}
		return a.SegmentID.String() < b.SegmentID.String()
	}
	best := map[uuid.UUID]passageChoice{}
	for index, group := range groups {
		for _, member := range group.Members {
			candidate := choiceFor(member, index)
			if old, ok := best[member.DocumentID]; !ok || better(candidate, old) {
				best[member.DocumentID] = candidate
			}
		}
	}
	out := make([]FusedBestPassage, 0, len(fused.Documents))
	for _, doc := range fused.Documents {
		if selection, ok := best[doc.DocumentID]; ok {
			out = append(out, selection.FusedBestPassage)
		} else {
			out = append(out, FusedBestPassage{DocumentID: doc.DocumentID, GroupIndex: -1, TopicTier: "unsupported"})
		}
	}
	return out, nil
}

// LoadAndSelectFusedBestPassages is the first internal vertical handoff from
// selected, rechecked document candidates to one coherent best segment per
// document. It never calls a model, scores semantic percentages, or returns
// private text. The eventual public response must recheck all evidence again.
func LoadAndSelectFusedBestPassages(ctx context.Context, user uuid.UUID, q StructuredWindowRequest,
	w StructuredWindow, fused FusedCandidateEvidence, store CurrentSpanRangeStore) ([]FusedBestPassage, error) {
	groups, err := LoadFusedPassageOverlap(ctx, user, fused, w, store)
	if err != nil {
		return nil, err
	}
	return SelectFusedBestPassages(q, w, fused, groups)
}
