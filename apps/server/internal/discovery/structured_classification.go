package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

const maxClassifiedSegmentsPerDocument = 3

type ClassificationEvidenceQuery struct {
	DocumentIDs []uuid.UUID
	Emotions    []string // only deployed emotions-v2 base labels
	Themes      []string // only deployed themes-v2 labels
}

type ClassifiedSegment struct {
	DocumentID          uuid.UUID
	SegmentID           uuid.UUID
	SegmentationRunID   uuid.UUID
	ClassificationRunID uuid.UUID
	FirstSpanID         uuid.UUID
	LastSpanID          uuid.UUID
	Emotions            []string // intersection of the requested and selected stored labels
	Themes              []string
}

type ClassifiedDocumentEvidence struct {
	DocumentID uuid.UUID
	Segments   []ClassifiedSegment
	Limited    bool
}

func (q ClassificationEvidenceQuery) validate() error {
	if len(q.DocumentIDs) == 0 || len(q.DocumentIDs) > MaxStructuredDocuments || len(q.Emotions)+len(q.Themes) == 0 ||
		len(q.Emotions) > 12 || len(q.Themes) > 16 {
		return ErrInvalidCandidate
	}
	ids := map[uuid.UUID]bool{}
	for _, id := range q.DocumentIDs {
		if id == uuid.Nil || ids[id] {
			return ErrInvalidCandidate
		}
		ids[id] = true
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return err
	}
	for _, group := range []struct {
		values  []string
		allowed map[string]bool
	}{{q.Emotions, emotions}, {q.Themes, themes}} {
		seen := map[string]bool{}
		for _, label := range group.values {
			if !group.allowed[label] || seen[label] {
				return ErrInvalidCandidate
			}
			seen[label] = true
		}
	}
	return nil
}

type ClassifiedEvidenceStore interface {
	// A current, permission-scoped matching passage, never an embedding score
	// or proof of the user's intent. This is not exposed in any public route.
	LoadClassifiedEvidence(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error)
}
