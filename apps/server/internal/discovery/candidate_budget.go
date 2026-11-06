package discovery

import (
	"errors"

	"github.com/google/uuid"
)

const MaxSegmentsPerDocument = 3

var ErrInvalidCandidate = errors.New("invalid Discovery candidate")

type CandidateSelection[T any] struct {
	Items            []T
	CandidateLimited bool
}

type SegmentCandidate struct {
	DocumentID uuid.UUID
	SegmentID  uuid.UUID
}

// SelectStructuredCandidates enforces Phase 0 quotas on *already authorized*
// distinct-document candidates supplied in lane rank order. Authorization
// must happen in SQL before candidate retrieval/limits; this cannot check it.
// Truncated input flags come from independently bounded source queries.
func SelectStructuredCandidates(preferred, general []uuid.UUID, preferredTruncated, generalTruncated bool) (CandidateSelection[uuid.UUID], error) {
	result := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}, CandidateLimited: preferredTruncated || generalTruncated}
	seen := map[uuid.UUID]bool{}
	preferredSet := map[uuid.UUID]bool{}
	for _, id := range preferred {
		if id == uuid.Nil {
			return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
		}
		preferredSet[id] = true
	}
	add := func(ids []uuid.UUID, quota int, generalPool bool) error {
		added := 0
		for _, id := range ids {
			if id == uuid.Nil {
				return ErrInvalidCandidate
			}
			if seen[id] || generalPool && preferredSet[id] {
				continue
			}
			if len(result.Items) >= MaxStructuredDocuments || added >= quota {
				continue
			}
			seen[id] = true
			result.Items = append(result.Items, id)
			added++
		}
		return nil
	}
	// Reserve author candidates, then keep strong alternatives. If the
	// general pool cannot fill the window, allow more preferred candidates.
	if err := add(preferred, PreferredAuthorDocumentQuota, false); err != nil {
		return CandidateSelection[uuid.UUID]{}, err
	}
	if err := add(general, MaxStructuredDocuments, true); err != nil {
		return CandidateSelection[uuid.UUID]{}, err
	}
	if len(result.Items) < MaxStructuredDocuments {
		if err := add(preferred, MaxStructuredDocuments, false); err != nil {
			return CandidateSelection[uuid.UUID]{}, err
		}
	}
	for _, source := range [][]uuid.UUID{preferred, general} {
		for _, id := range source {
			if !seen[id] {
				result.CandidateLimited = true
			}
		}
	}
	return result, nil
}

// SelectSemanticCandidates is post-authorization, post-ANN window shaping;
// future SQL must independently prefilter permission/author scope and overfetch
// sufficiently for document diversity. A window cap never claims completeness.
func SelectSemanticCandidates(preferred, general []SegmentCandidate, preferredTruncated, generalTruncated bool) (CandidateSelection[SegmentCandidate], error) {
	result := CandidateSelection[SegmentCandidate]{Items: []SegmentCandidate{}, CandidateLimited: preferredTruncated || generalTruncated}
	seen := map[uuid.UUID]uuid.UUID{} // segment ID -> document ID
	counts := map[uuid.UUID]int{}
	preferredDocs := map[uuid.UUID]bool{}
	preferredSet := map[uuid.UUID]bool{}
	for _, candidate := range preferred {
		if candidate.DocumentID == uuid.Nil || candidate.SegmentID == uuid.Nil {
			return CandidateSelection[SegmentCandidate]{}, ErrInvalidCandidate
		}
		preferredSet[candidate.DocumentID] = true
	}
	add := func(candidates []SegmentCandidate, segmentQuota, documentQuota int, reserve, generalPool bool) error {
		added := 0
		for _, candidate := range candidates {
			if candidate.DocumentID == uuid.Nil || candidate.SegmentID == uuid.Nil {
				return ErrInvalidCandidate
			}
			if generalPool && preferredSet[candidate.DocumentID] {
				continue
			}
			if owner, exists := seen[candidate.SegmentID]; exists {
				if owner != candidate.DocumentID {
					return ErrInvalidCandidate
				}
				continue
			}
			if len(result.Items) >= MaxSemanticSegments || added >= segmentQuota ||
				counts[candidate.DocumentID] >= MaxSegmentsPerDocument ||
				(counts[candidate.DocumentID] == 0 && len(counts) >= documentQuota) ||
				(reserve && counts[candidate.DocumentID] == 0 && len(preferredDocs) >= PreferredAuthorDocumentQuota) {
				continue
			}
			seen[candidate.SegmentID] = candidate.DocumentID
			result.Items = append(result.Items, candidate)
			counts[candidate.DocumentID]++
			if reserve {
				preferredDocs[candidate.DocumentID] = true
			}
			added++
		}
		return nil
	}
	if err := add(preferred, PreferredAuthorSegmentQuota, MaxSemanticDocuments, true, false); err != nil {
		return CandidateSelection[SegmentCandidate]{}, err
	}
	if err := add(general, MaxSemanticSegments, MaxSemanticDocuments, false, true); err != nil {
		return CandidateSelection[SegmentCandidate]{}, err
	}
	if len(result.Items) < MaxSemanticSegments && len(counts) < MaxSemanticDocuments {
		if err := add(preferred, MaxSemanticSegments, MaxSemanticDocuments, false, false); err != nil {
			return CandidateSelection[SegmentCandidate]{}, err
		}
	}
	for _, source := range [][]SegmentCandidate{preferred, general} {
		for _, candidate := range source {
			if _, included := seen[candidate.SegmentID]; !included {
				result.CandidateLimited = true
			}
		}
	}
	return result, nil
}
