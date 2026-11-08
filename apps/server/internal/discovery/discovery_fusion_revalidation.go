package discovery

import (
	"context"

	"github.com/google/uuid"
)

// FusedCandidateEvidence is an INTERNAL fresh authorization handoff for a
// bounded candidate fusion. It is not a scored/document result, a classification
// status, or an atomic public HTTP authorization guarantee. Selected private
// aliases, taxonomy runs, snippets and cited pages need separate checks.
type FusedCandidateEvidence struct {
	Documents  []StructuredEvidence
	Candidates DiscoveryCandidateFusion
}

type DiscoveryFusionStores struct {
	Evidence    StructuredEvidenceStore
	Revalidator StructuredEvidenceRevalidator
	ANN         ANNCandidateStore
}

// RecheckFusedCandidates refuses any missing/revoked document, changed
// permitted metadata/Person relationship, or ANN segment displaced by a
// current profile/revision/permission change. Neither an unavailable lane nor
// a capped window is reinterpreted as a nonmatch. A future HTTP response MUST
// make another current authorization and revision check before delivery.
func (s DiscoveryFusionStores) RecheckFusedCandidates(ctx context.Context, user uuid.UUID,
	fusion DiscoveryCandidateFusion, annQuery *ANNQuery) (FusedCandidateEvidence, error) {
	if user == uuid.Nil || s.Evidence == nil || s.Revalidator == nil ||
		len(fusion.Documents) == 0 || len(fusion.Documents) > MaxStructuredDocuments ||
		annQuery != nil && (s.ANN == nil || annQuery.validate() != nil) {
		return FusedCandidateEvidence{}, ErrInvalidCandidate
	}
	ids := make([]uuid.UUID, 0, len(fusion.Documents))
	seen := map[uuid.UUID]bool{}
	annSelected := map[uuid.UUID]ANNCandidate{}
	for _, doc := range fusion.Documents {
		if doc.DocumentID == uuid.Nil || seen[doc.DocumentID] ||
			doc.Structured && fusion.StructuredUnavailable ||
			doc.ANN && annQuery == nil || doc.ANN && (fusion.ANNUnavailable || len(doc.ANNReferences) == 0) ||
			!doc.ANN && len(doc.ANNReferences) > 0 || !doc.Structured && !doc.ANN {
			return FusedCandidateEvidence{}, ErrInvalidCandidate
		}
		seen[doc.DocumentID] = true
		ids = append(ids, doc.DocumentID)
		for _, segment := range doc.ANNReferences {
			if segment.DocumentID != doc.DocumentID || segment.SegmentID == uuid.Nil || segment.EmbeddingID == uuid.Nil || segment.EmbeddingRunID == uuid.Nil ||
				segment.SegmentationRunID == uuid.Nil || !validDigest(segment.ContentSHA256) || annSelected[segment.SegmentID].SegmentID != uuid.Nil {
				return FusedCandidateEvidence{}, ErrInvalidCandidate
			}
			annSelected[segment.SegmentID] = segment
		}
	}
	evidence, err := s.Evidence.LoadStructuredEvidence(ctx, user, ids)
	if err != nil {
		return FusedCandidateEvidence{}, err
	}
	if len(evidence) != len(ids) {
		return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
	}
	byID := map[uuid.UUID]StructuredEvidence{}
	for _, doc := range evidence {
		if !seen[doc.DocumentID] || byID[doc.DocumentID].DocumentID != uuid.Nil {
			return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
		}
		byID[doc.DocumentID] = doc
	}
	for _, id := range ids {
		if byID[id].DocumentID == uuid.Nil {
			return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
		}
	}
	// The authorized evidence loader orders documents by UUID; shape the same
	// bounded set in candidate order without changing or pooling evidence.
	ordered := make([]StructuredEvidence, 0, len(ids))
	for _, id := range ids {
		ordered = append(ordered, byID[id])
	}
	if annQuery != nil {
		fresh, err := s.ANN.FindANN(ctx, user, *annQuery)
		if err != nil {
			return FusedCandidateEvidence{}, err
		}
		// An empty approximate ANN window may accompany checked structured
		// candidates. Recheck that it stayed empty; a new ANN hit cannot be
		// silently ignored as proof of a complete semantic nonmatch.
		if len(annSelected) == 0 && (len(fresh.Segments) != 0 || fresh.Limited != fusion.ANNLimited) {
			return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
		}
		current := map[uuid.UUID]ANNCandidate{}
		for _, segment := range fresh.Segments {
			if segment.SegmentID == uuid.Nil || current[segment.SegmentID].SegmentID != uuid.Nil {
				return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
			}
			current[segment.SegmentID] = segment
		}
		for id, expected := range annSelected {
			actual, ok := current[id]
			if !ok || actual.DocumentID != expected.DocumentID || actual.EmbeddingID != expected.EmbeddingID ||
				actual.Cosine != expected.Cosine || actual.SegmentationRunID != expected.SegmentationRunID ||
				actual.EmbeddingRunID != expected.EmbeddingRunID || actual.FirstSpanID != expected.FirstSpanID ||
				actual.LastSpanID != expected.LastSpanID || actual.ContentSHA256 != expected.ContentSHA256 {
				return FusedCandidateEvidence{}, ErrStructuredEvidenceChanged
			}
		}
	}
	if err := s.Revalidator.RevalidateStructuredEvidence(ctx, user, ordered); err != nil {
		return FusedCandidateEvidence{}, err
	}
	// Avoid exposing caller-owned mutable references in a checked handoff.
	checked := fusion
	checked.Documents = make([]DiscoveryCandidateDocument, len(fusion.Documents))
	for i, doc := range fusion.Documents {
		checked.Documents[i] = doc
		checked.Documents[i].ANNReferences = append([]ANNCandidate(nil), doc.ANNReferences...)
	}
	return FusedCandidateEvidence{Documents: ordered, Candidates: checked}, nil
}
