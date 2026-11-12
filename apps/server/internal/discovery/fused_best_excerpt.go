package discovery

import (
	"context"
	"reflect"

	"github.com/google/uuid"
)

// FusedBestExcerpt is an INTERNAL handoff, not a public result or response-time
// permission grant. Only current, independently rechecked classified or
// profile-matched ANN best segments can supply text/pages; metadata-only
// candidates never acquire an invented passage.
type FusedBestExcerpt struct {
	Candidate        FusedTopicalCandidate
	Excerpt          *StructuredPassageText    // nil for metadata-only and ANN-only candidates
	ExcerptStatus    string                    // checked_classification, checked_ann, metadata_only, ann_excerpt_unavailable
	classifiedSource classifiedSourceReference // only the chosen checked classified segment, no labels/text/pages
}

// Optional: if no ANN reader is supplied, an ANN-only excerpt stays explicitly
// unavailable. Supplying one never silently substitutes a different profile.
type ANNExcerptSource struct {
	Reader ANNPassageTextStore
	Query  ANNQuery
}

// PrepareFusedBestExcerpts reuses the existing Phase 2 delivery rechecks for
// classified excerpts, and the selected-ANN reader for ANN-only excerpts.
// It never borrows an overlap member's text or a document-level matched label.
// A configured ANN reader failure suppresses the whole handoff rather than
// being treated as a missing excerpt. Future HTTP delivery must reauthorize
// every document, Person and source again at the response boundary.
func (s StructuredWindowStores) PrepareFusedBestExcerpts(ctx context.Context, user uuid.UUID, q StructuredWindowRequest,
	w StructuredWindow, fused FusedCandidateEvidence, groups []PassageOverlapGroup, ann *ANNExcerptSource) ([]FusedBestExcerpt, error) {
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
	// Only best ANN segments without an already rechecked classified excerpt
	// need an additional current permission/profile/hash/citation read.
	annRefs := []ANNCandidate{}
	for _, candidate := range ordered {
		if candidate.BestSegmentID == uuid.Nil {
			continue
		}
		classified := false
		for _, text := range byDoc[candidate.DocumentID].Passages {
			if text.SegmentID == candidate.BestSegmentID {
				classified = true
				break
			}
		}
		if classified || ann == nil {
			continue
		}
		found := false
		for _, source := range fused.Candidates.Documents {
			if source.DocumentID != candidate.DocumentID {
				continue
			}
			for _, ref := range source.ANNReferences {
				if ref.SegmentID == candidate.BestSegmentID {
					annRefs = append(annRefs, ref)
					found = true
					break
				}
			}
			break
		}
		if !found {
			return nil, ErrStructuredEvidenceChanged
		}
	}
	annTexts := map[uuid.UUID]StructuredPassageText{}
	if len(annRefs) > 0 {
		if ann.Reader == nil || ann.Query.validate() != nil {
			return nil, ErrANNUnavailable
		}
		validate := func(read []StructuredPassageText) error {
			expected := make([]ClassifiedSegment, 0, len(annRefs)) // shared bounded excerpt/page shape validation
			for _, ref := range annRefs {
				expected = append(expected, ClassifiedSegment{DocumentID: ref.DocumentID, SegmentID: ref.SegmentID})
			}
			return validateStructuredPassageTexts(expected, read)
		}
		first, err := ann.Reader.LoadANNPassageTexts(ctx, user, ann.Query, annRefs)
		if err != nil {
			return nil, err
		}
		if err := validate(first); err != nil {
			return nil, err
		}
		second, err := ann.Reader.LoadANNPassageTexts(ctx, user, ann.Query, annRefs)
		if err != nil {
			return nil, err
		}
		if err := validate(second); err != nil || !reflect.DeepEqual(first, second) {
			return nil, ErrStructuredEvidenceChanged
		}
		// Classified text was prepared before the ANN reads. Neither a new
		// classification run nor changed page links may survive those reads.
		if q.Taxonomy != nil && !w.ClassificationUnavailable && len(w.Evidence) > 0 {
			ids := make([]uuid.UUID, 0, len(w.Evidence))
			for _, doc := range w.Evidence {
				ids = append(ids, doc.DocumentID)
			}
			if err := s.recheckPreparedClassification(ctx, user, q, w, ids); err != nil {
				return nil, err
			}
			expectedSegments := []ClassifiedSegment{}
			for _, doc := range w.Passages {
				expectedSegments = append(expectedSegments, doc.Segments...)
			}
			if len(expectedSegments) > 0 {
				if s.PassageText == nil {
					return nil, ErrStructuredEvidenceUnavailable
				}
				fresh, err := s.PassageText.LoadStructuredPassageTexts(ctx, user, expectedSegments)
				if err != nil {
					return nil, err
				}
				if err := validateStructuredPassageTexts(expectedSegments, fresh); err != nil {
					return nil, err
				}
				checked := map[uuid.UUID]StructuredPassageText{}
				for _, doc := range prepared.Documents {
					for _, text := range doc.Passages {
						checked[text.SegmentID] = text
					}
				}
				for _, text := range fresh {
					if !reflect.DeepEqual(checked[text.SegmentID], text) {
						return nil, ErrStructuredEvidenceChanged
					}
				}
			}
		}
		if s.Revalidator == nil {
			return nil, ErrStructuredEvidenceUnavailable
		}
		if err := s.Revalidator.RevalidateStructuredEvidence(ctx, user, fused.Documents); err != nil {
			return nil, err
		}
		if err := s.recheckAllSelectedPersons(ctx, user, q); err != nil {
			return nil, err
		}
		for _, text := range second {
			annTexts[text.SegmentID] = text
		}
	}
	classifiedSources := map[uuid.UUID]ClassifiedSegment{}
	for _, document := range w.Passages {
		for _, source := range document.Segments {
			if source.SegmentID == uuid.Nil || classifiedSources[source.SegmentID].SegmentID != uuid.Nil || source.DocumentID != document.DocumentID {
				return nil, ErrStructuredEvidenceChanged
			}
			classifiedSources[source.SegmentID] = source
		}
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
					source, ok := classifiedSources[candidate.BestSegmentID]
					if !ok || source.DocumentID != candidate.DocumentID || source.ClassificationRunID == uuid.Nil || source.SegmentationRunID == uuid.Nil || source.FirstSpanID == uuid.Nil || source.LastSpanID == uuid.Nil {
						return nil, ErrStructuredEvidenceChanged
					}
					item.classifiedSource = classifiedSourceReference{classificationRunID: source.ClassificationRunID,
						segmentationRunID: source.SegmentationRunID, firstSpanID: source.FirstSpanID, lastSpanID: source.LastSpanID}
					item.Excerpt = &copyText
					item.ExcerptStatus = "checked_classification"
					break
				}
			}
		}
		if item.Excerpt == nil {
			if text, ok := annTexts[candidate.BestSegmentID]; ok && text.DocumentID == candidate.DocumentID {
				copyText := text
				copyText.Pages = append([]int(nil), text.Pages...)
				item.Excerpt = &copyText
				item.ExcerptStatus = "checked_ann"
			}
		}
		if (candidate.TopicTier == "exact" || candidate.TopicTier == "adjacent" ||
			ann != nil && candidate.TopicTier == "semantic_candidate") && item.Excerpt == nil {
			return nil, ErrStructuredEvidenceChanged
		}
		out = append(out, item)
	}
	return out, nil
}
