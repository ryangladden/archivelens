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
	Themes      []string // only labels in the current additive theme taxonomy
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

func (q ClassificationEvidenceQuery) requiresV3Theme() (bool, error) {
	return jobs.ThemeLabelsRequireV3(q.Themes)
}

func (q ClassificationEvidenceQuery) validate() error {
	if len(q.DocumentIDs) == 0 || len(q.DocumentIDs) > MaxStructuredDocuments {
		return ErrInvalidCandidate
	}
	ids := map[uuid.UUID]bool{}
	for _, id := range q.DocumentIDs {
		if id == uuid.Nil || ids[id] {
			return ErrInvalidCandidate
		}
		ids[id] = true
	}
	return validateClassificationLabels(q.Emotions, q.Themes)
}

func validateClassificationLabels(requestedEmotions, requestedThemes []string) error {
	if len(requestedEmotions)+len(requestedThemes) == 0 || len(requestedEmotions) > 12 || len(requestedThemes) > 16 {
		return ErrInvalidCandidate
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return err
	}
	for _, group := range []struct {
		values  []string
		allowed map[string]bool
	}{{requestedEmotions, emotions}, {requestedThemes, themes}} {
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

// ClassificationStatus is about complete current stored classification, not
// model accuracy or document relevance. Unknown is never a negative match.
type ClassificationStatus struct {
	DocumentID uuid.UUID
	Status     string // matched, not_matched, unknown
}

// ClassificationCriterionStatus is a per-label fact about a complete current
// run, not a document relevance judgment. A capped passage preview cannot
// establish a nonmatch; only the complete checked run can.
type ClassificationCriterionStatus struct {
	DocumentID          uuid.UUID
	Criterion           ScoreCriterion // emotion or theme
	Label               string
	Status              string    // matched, not_matched, unknown
	ClassificationRunID uuid.UUID // only usable when status is verified
	SegmentationRunID   uuid.UUID
}

type ClassifiedCriteriaStore interface {
	LoadClassificationCriteria(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]ClassificationCriterionStatus, error)
}

type ClassifiedStatusStore interface {
	// Every status is computed from one permission-scoped SQL statement. A
	// future public response must recheck permissions and revisions again.
	LoadClassificationStatus(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]ClassificationStatus, error)
}

type ClassifiedCandidateSource interface {
	FindClassificationCandidates(context.Context, uuid.UUID, ClassificationCandidateQuery) (CandidateSelection[uuid.UUID], error)
}

type ClassifiedCandidateFilter interface {
	// Returns only complete current classification matches among the supplied
	// bounded IDs. This is NOT a standalone taxonomy search: other authorized
	// documents outside this input window are not considered.
	FilterCurrentClassifiedCandidates(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]uuid.UUID, error)
}

type ClassifiedEvidenceStore interface {
	// A current, permission-scoped matching passage, never an embedding score
	// or proof of the user's intent. This is not exposed in any public route.
	LoadClassifiedEvidence(context.Context, uuid.UUID, ClassificationEvidenceQuery) ([]ClassifiedDocumentEvidence, error)
}
