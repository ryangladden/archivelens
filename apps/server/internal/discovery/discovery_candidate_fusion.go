package discovery

import (
	"math"

	"github.com/google/uuid"
)

// DiscoveryCandidateFusion is a bounded INTERNAL selection of document IDs
// from independent authorized readers. It is not a score, a result card,
// proof of semantic nonmatching, or a response-time authorization grant.
// In particular an ANN window may omit eligible documents even when not full.
type DiscoveryCandidateFusion struct {
	Documents             []DiscoveryCandidateDocument
	Limited               bool
	StructuredLimited     bool
	ANNLimited            bool
	StructuredUnavailable bool
	ANNUnavailable        bool
}

type DiscoveryCandidateDocument struct {
	DocumentID         uuid.UUID
	Structured         bool
	ANN                bool
	ANNReferences      []ANNCandidate // raw references only; never calibrated relevance or a snippet
	ANNPassagesLimited bool
}

type DiscoveryFusionInput struct {
	Structured            CandidateSelection[uuid.UUID]
	ANN                   *ANNWindow
	StructuredRequested   bool
	ANNRequested          bool
	StructuredUnavailable bool
	ANNUnavailable        bool
}

// ShapeDiscoveryCandidateFusion reserves half the document window for each
// requested, available source, then fills from either lane without counting a
// duplicate document twice. It never sums segment similarities, treats an
// unavailable source as a negative, or upgrades truncated evidence to a full
// result. Callers MUST load and recheck every selected document and segment
// before any private detail may be used in a future HTTP response.
func ShapeDiscoveryCandidateFusion(input DiscoveryFusionInput) (DiscoveryCandidateFusion, error) {
	if !input.StructuredRequested && !input.ANNRequested ||
		input.StructuredUnavailable && !input.StructuredRequested || input.ANNUnavailable && !input.ANNRequested ||
		input.StructuredUnavailable && (len(input.Structured.Items) > 0 || input.Structured.CandidateLimited) ||
		input.ANNUnavailable && input.ANN != nil || !input.ANNRequested && input.ANN != nil ||
		input.ANNRequested && !input.ANNUnavailable && input.ANN == nil ||
		!input.StructuredRequested && (len(input.Structured.Items) > 0 || input.Structured.CandidateLimited) ||
		len(input.Structured.Items) > MaxStructuredDocuments || input.ANN != nil && len(input.ANN.Segments) > MaxANNCandidateSegments {
		return DiscoveryCandidateFusion{}, ErrInvalidCandidate
	}
	if (!input.StructuredRequested || input.StructuredUnavailable) && (!input.ANNRequested || input.ANNUnavailable) {
		return DiscoveryCandidateFusion{}, ErrStructuredEvidenceUnavailable
	}
	seenStructured := map[uuid.UUID]bool{}
	for _, id := range input.Structured.Items {
		if id == uuid.Nil || seenStructured[id] {
			return DiscoveryCandidateFusion{}, ErrInvalidCandidate
		}
		seenStructured[id] = true
	}
	annDocs := []uuid.UUID{}
	annByDoc := map[uuid.UUID][]ANNCandidate{}
	seenSegments := map[uuid.UUID]bool{}
	if input.ANN != nil {
		for _, segment := range input.ANN.Segments {
			if segment.DocumentID == uuid.Nil || segment.SegmentID == uuid.Nil || segment.EmbeddingID == uuid.Nil || segment.SegmentationRunID == uuid.Nil ||
				segment.EmbeddingRunID == uuid.Nil || segment.FirstSpanID == uuid.Nil || segment.LastSpanID == uuid.Nil || !validDigest(segment.ContentSHA256) ||
				math.IsNaN(segment.Cosine) || math.IsInf(segment.Cosine, 0) || segment.Cosine < -1.001 || segment.Cosine > 1.001 || seenSegments[segment.SegmentID] {
				return DiscoveryCandidateFusion{}, ErrInvalidCandidate
			}
			seenSegments[segment.SegmentID] = true
			if _, ok := annByDoc[segment.DocumentID]; !ok {
				annDocs = append(annDocs, segment.DocumentID)
			}
			annByDoc[segment.DocumentID] = append(annByDoc[segment.DocumentID], segment)
		}
	}
	result := DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{},
		StructuredUnavailable: input.StructuredUnavailable, ANNUnavailable: input.ANNUnavailable,
		StructuredLimited: input.Structured.CandidateLimited, ANNLimited: input.ANN != nil && input.ANN.Limited}
	selected := map[uuid.UUID]bool{}
	add := func(ids []uuid.UUID, quota int) {
		added := 0
		for _, id := range ids {
			if len(result.Documents) == MaxStructuredDocuments || added == quota {
				return
			}
			if selected[id] {
				continue
			}
			selected[id] = true
			result.Documents = append(result.Documents, DiscoveryCandidateDocument{DocumentID: id})
			added++
		}
	}
	if input.StructuredRequested && !input.StructuredUnavailable && input.ANNRequested && !input.ANNUnavailable {
		add(input.Structured.Items, MaxStructuredDocuments/2)
		add(annDocs, MaxStructuredDocuments/2)
	}
	add(input.Structured.Items, MaxStructuredDocuments)
	add(annDocs, MaxStructuredDocuments)
	for i := range result.Documents {
		doc := &result.Documents[i]
		doc.Structured = seenStructured[doc.DocumentID]
		if segments, ok := annByDoc[doc.DocumentID]; ok {
			doc.ANN = true
			const maxPassageReferences = MaxAdditionalPassages + 1
			if len(segments) > maxPassageReferences {
				doc.ANNPassagesLimited = true
				result.ANNLimited = true
				segments = segments[:maxPassageReferences]
			}
			doc.ANNReferences = append([]ANNCandidate(nil), segments...)
		}
	}
	result.Limited = result.StructuredLimited || result.ANNLimited
	for _, id := range input.Structured.Items {
		if !selected[id] {
			result.StructuredLimited = true
			result.Limited = true
		}
	}
	for _, id := range annDocs {
		if !selected[id] {
			result.ANNLimited = true
			result.Limited = true
		}
	}
	return result, nil
}
