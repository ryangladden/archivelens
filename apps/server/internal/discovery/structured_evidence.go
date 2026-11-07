package discovery

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// StructuredEvidence is an internal, read-only Phase 2 building block. It is
// NOT a search result, score, authorization grant, or public API response.
// All populated identity/edge fields must be selected in permission-scoped SQL.
type StructuredEvidence struct {
	DocumentID    uuid.UUID
	Title         string
	DocumentType  string
	DocumentDate  *time.Time // start of explicitly stored day or year; nil means unknown
	DatePrecision string     // day, year, or empty when undated
	UpdatedAt     time.Time  // revision check only; never a relevance signal
	People        []ConfirmedAssociation
	Edges         []ConfirmedEdge
	PeopleLimited bool
	EdgesLimited  bool
}

type ConfirmedAssociation struct {
	PersonID uuid.UUID
	Name     string
	Role     string // author or mention, confirmed association only
}

type ConfirmedEdge struct {
	FromPersonID uuid.UUID
	ToPersonID   uuid.UUID
	Relationship string
	Scope        string // to_user (self edge), to_user_direct (user-owned label), or to_author (author edge); direct has nil FromPersonID
}

const maxStructuredPeoplePerDocument = 32
const maxStructuredEdgesPerDocument = 64

type StructuredEvidenceStore interface {
	// Requires the authenticated user ID and bounded, untrusted document IDs.
	// Revocations and revisions still need a final recheck before future
	// public delivery; the current implementation has no public caller.
	LoadStructuredEvidence(context.Context, uuid.UUID, []uuid.UUID) ([]StructuredEvidence, error)
}
