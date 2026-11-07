package discovery

import (
	"reflect"
	"sort"

	"github.com/google/uuid"
)

// PassageOverlapGroup is a navigation/deduplication hint from authorized
// ordered span geometry. It is NOT a scored passage: distinct members may
// carry different taxonomy or semantic evidence that must never be borrowed
// across segments. No snippet, page range, or verified label is inferred here.
type PassageOverlapGroup struct {
	DocumentID        uuid.UUID
	SegmentationRunID uuid.UUID
	Members           []CurrentSegmentSpanRange
}

// ReferencesForFusedPassages gathers only segments from rechecked candidate
// documents and a compatible checked structured window. It refuses changed
// structured document evidence or conflicting lane references to the same
// segment instead of mixing different runs or documents into one passage.
func ReferencesForFusedPassages(fused FusedCandidateEvidence, structured StructuredWindow) ([]SpanRangeReference, error) {
	if len(fused.Documents) == 0 || len(fused.Documents) != len(fused.Candidates.Documents) || len(fused.Documents) > MaxStructuredDocuments {
		return nil, ErrInvalidCandidate
	}
	checked := map[uuid.UUID]StructuredEvidence{}
	selected := map[uuid.UUID]DiscoveryCandidateDocument{}
	for i, doc := range fused.Documents {
		candidate := fused.Candidates.Documents[i]
		if doc.DocumentID == uuid.Nil || doc.DocumentID != candidate.DocumentID || checked[doc.DocumentID].DocumentID != uuid.Nil {
			return nil, ErrStructuredEvidenceChanged
		}
		checked[doc.DocumentID] = doc
		selected[doc.DocumentID] = candidate
	}
	structuredDocs := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range structured.Evidence {
		if doc.DocumentID == uuid.Nil || structuredDocs[doc.DocumentID].DocumentID != uuid.Nil {
			return nil, ErrStructuredEvidenceChanged
		}
		structuredDocs[doc.DocumentID] = doc
	}
	for id, candidate := range selected {
		if candidate.Structured {
			if old, ok := structuredDocs[id]; !ok || !reflect.DeepEqual(old, checked[id]) {
				return nil, ErrStructuredEvidenceChanged
			}
		}
	}
	refs := make([]SpanRangeReference, 0, MaxFusedSpanRangeReferences)
	byID := map[uuid.UUID]SpanRangeReference{}
	add := func(ref SpanRangeReference) error {
		if ref.DocumentID == uuid.Nil || ref.SegmentID == uuid.Nil || ref.SegmentationRunID == uuid.Nil ||
			ref.FirstSpanID == uuid.Nil || ref.LastSpanID == uuid.Nil {
			return ErrStructuredEvidenceChanged
		}
		if old, ok := byID[ref.SegmentID]; ok {
			if old != ref {
				return ErrStructuredEvidenceChanged
			}
			return nil // same segment from both lanes, never two passages or two scores
		}
		if len(refs) == MaxFusedSpanRangeReferences {
			return ErrInvalidCandidate
		}
		byID[ref.SegmentID] = ref
		refs = append(refs, ref)
		return nil
	}
	for _, candidate := range fused.Candidates.Documents {
		for _, ann := range candidate.ANNReferences {
			if ann.DocumentID != candidate.DocumentID || !candidate.ANN {
				return nil, ErrStructuredEvidenceChanged
			}
			if err := add(SpanRangeReference{ann.DocumentID, ann.SegmentID, ann.SegmentationRunID, ann.FirstSpanID, ann.LastSpanID}); err != nil {
				return nil, err
			}
		}
	}
	seenClassified := map[uuid.UUID]bool{}
	for _, doc := range structured.Passages {
		if seenClassified[doc.DocumentID] {
			return nil, ErrStructuredEvidenceChanged
		}
		seenClassified[doc.DocumentID] = true
		candidate, ok := selected[doc.DocumentID]
		if !ok {
			continue
		} // deliberately capped out of this candidate window
		if !candidate.Structured || len(doc.Segments) > maxClassifiedSegmentsPerDocument {
			return nil, ErrStructuredEvidenceChanged
		}
		for _, seg := range doc.Segments {
			if seg.DocumentID != doc.DocumentID {
				return nil, ErrStructuredEvidenceChanged
			}
			if err := add(SpanRangeReference{seg.DocumentID, seg.SegmentID, seg.SegmentationRunID, seg.FirstSpanID, seg.LastSpanID}); err != nil {
				return nil, err
			}
		}
	}
	return refs, nil
}

// GroupCurrentPassageRanges uses CURRENT, permission-checked span ordinals,
// never UUID ordering or page-number interpolation. Two different windows
// collapse as a display group only when they share at least 80% of the
// shorter window's spans and are in the same document and segmentation run.
// Pairwise (not transitive) comparison avoids a chain of small overlaps
// collapsing an entire document. Distinct segment evidence stays separate.
func GroupCurrentPassageRanges(refs []SpanRangeReference, read []CurrentSegmentSpanRange) ([]PassageOverlapGroup, error) {
	if len(refs) == 0 || len(refs) > MaxFusedSpanRangeReferences || len(read) != len(refs) {
		return nil, ErrInvalidCandidate
	}
	expected := map[uuid.UUID]SpanRangeReference{}
	for _, ref := range refs {
		if ref.DocumentID == uuid.Nil || ref.SegmentID == uuid.Nil || ref.SegmentationRunID == uuid.Nil ||
			ref.FirstSpanID == uuid.Nil || ref.LastSpanID == uuid.Nil || expected[ref.SegmentID].SegmentID != uuid.Nil {
			return nil, ErrInvalidCandidate
		}
		expected[ref.SegmentID] = ref
	}
	ordered := make([]CurrentSegmentSpanRange, 0, len(read))
	seen := map[uuid.UUID]bool{}
	for _, item := range read {
		if seen[item.SegmentID] || expected[item.SegmentID] != item.SpanRangeReference ||
			item.FirstOrdinal < 0 || item.LastOrdinal < item.FirstOrdinal || int64(item.LastOrdinal) > 1<<31-1 {
			return nil, ErrStructuredEvidenceChanged
		}
		seen[item.SegmentID] = true
		ordered = append(ordered, item)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.DocumentID != b.DocumentID {
			return a.DocumentID.String() < b.DocumentID.String()
		}
		if a.SegmentationRunID != b.SegmentationRunID {
			return a.SegmentationRunID.String() < b.SegmentationRunID.String()
		}
		if a.FirstOrdinal != b.FirstOrdinal {
			return a.FirstOrdinal < b.FirstOrdinal
		}
		if a.LastOrdinal != b.LastOrdinal {
			return a.LastOrdinal < b.LastOrdinal
		}
		return a.SegmentID.String() < b.SegmentID.String()
	})
	groups := []PassageOverlapGroup{}
	for _, item := range ordered {
		placed := false
		for index := range groups {
			group := &groups[index]
			if group.DocumentID != item.DocumentID || group.SegmentationRunID != item.SegmentationRunID {
				continue
			}
			compatible := true
			for _, member := range group.Members {
				start := max(member.FirstOrdinal, item.FirstOrdinal)
				end := min(member.LastOrdinal, item.LastOrdinal)
				shorter := min(member.LastOrdinal-member.FirstOrdinal+1, item.LastOrdinal-item.FirstOrdinal+1)
				if end < start || (shorter == 1 && (member.FirstOrdinal != member.LastOrdinal || item.FirstOrdinal != item.LastOrdinal)) ||
					int64(end-start+1)*5 < int64(shorter)*4 {
					compatible = false
					break
				}
			}
			if compatible {
				group.Members = append(group.Members, item)
				placed = true
				break
			}
		}
		if !placed {
			groups = append(groups, PassageOverlapGroup{DocumentID: item.DocumentID, SegmentationRunID: item.SegmentationRunID, Members: []CurrentSegmentSpanRange{item}})
		}
	}
	return groups, nil
}
