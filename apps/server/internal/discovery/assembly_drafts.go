package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrAssemblyDraftNotFound = errors.New("Discovery review draft not found")
var ErrAssemblyDraftRequiresReview = errors.New("Discovery review draft requires fresh review")
var ErrAssemblyDraftUnavailable = errors.New("Discovery review draft storage unavailable")

type AssemblyDraftStore interface {
	Create(context.Context, uuid.UUID, uuid.UUID, []byte) error
	Get(context.Context, uuid.UUID, uuid.UUID) ([]byte, error)
	Delete(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	List(context.Context, uuid.UUID, *time.Time, uuid.UUID, int) ([]AssemblyDraftSummary, error)
}

type AssemblyDraftSummary struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

type AssemblyDraftPage struct {
	Drafts     []AssemblyDraftSummary `json:"drafts"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}

type SavedAssembly struct {
	ID     uuid.UUID      `json:"id"`
	Review AssemblyResult `json:"review"`
}

type OpenedAssembly struct {
	ID     uuid.UUID       `json:"id"`
	Input  AssemblyRequest `json:"input"` // only after current Person permissions are rechecked
	Review AssemblyResult  `json:"review"`
}

// SaveAssembly stores user-authored, untrusted draft input only after validating
// all criteria and checking current Person access. It is not a saved search.
func (s Service) SaveAssembly(ctx context.Context, user uuid.UUID, input AssemblyRequest) (SavedAssembly, error) {
	if s.Drafts == nil {
		return SavedAssembly{}, ErrAssemblyDraftUnavailable
	}
	review, err := s.validateAssemblyForUser(ctx, user, input, true)
	if err != nil {
		return SavedAssembly{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil || len(payload) > 12288 {
		return SavedAssembly{}, ErrInvalidAssembly
	}
	id := uuid.New()
	if err := s.Drafts.Create(ctx, user, id, payload); err != nil {
		return SavedAssembly{}, err
	}
	return SavedAssembly{ID: id, Review: review}, nil
}

// OpenAssembly revalidates stored JSON and the *current* user's Person/alias
// permissions before returning any private name or ID. The captured calendar
// date stays frozen across midnight; no model, document or edge is read.
func (s Service) OpenAssembly(ctx context.Context, user, id uuid.UUID) (OpenedAssembly, error) {
	if user == uuid.Nil || id == uuid.Nil {
		return OpenedAssembly{}, ErrAssemblyDraftNotFound
	}
	if s.Drafts == nil {
		return OpenedAssembly{}, ErrAssemblyDraftUnavailable
	}
	data, err := s.Drafts.Get(ctx, user, id)
	if err != nil {
		return OpenedAssembly{}, err
	}
	if len(data) == 0 || len(data) > 32768 {
		return OpenedAssembly{}, ErrAssemblyDraftRequiresReview
	}
	input, err := ParseAssemblyRequest(data)
	if err != nil {
		return OpenedAssembly{}, ErrAssemblyDraftRequiresReview
	}
	review, err := s.validateAssemblyForUser(ctx, user, input, false)
	if errors.Is(err, ErrInvalidAssembly) {
		return OpenedAssembly{}, ErrAssemblyDraftRequiresReview
	}
	if err != nil {
		return OpenedAssembly{}, err // distinguish infrastructure failure from revocation
	}
	return OpenedAssembly{ID: id, Input: input, Review: review}, nil
}

func (s Service) DeleteAssembly(ctx context.Context, user, id uuid.UUID) error {
	if user == uuid.Nil || id == uuid.Nil {
		return ErrAssemblyDraftNotFound
	}
	if s.Drafts == nil {
		return ErrAssemblyDraftUnavailable
	}
	deleted, err := s.Drafts.Delete(ctx, user, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrAssemblyDraftNotFound
	}
	return nil
}
