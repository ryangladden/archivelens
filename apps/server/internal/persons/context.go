package persons

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// "Me" is a private, explicit account-to-Person assertion, not a relationship
// to another Person or proof of a document association.
func (s *Service) SetSelf(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	p, err := s.store.Get(ctx, userID, personID)
	if err != nil {
		return Person{}, err
	}
	if p.RelationshipToYou != "" {
		return Person{}, ErrInvalid
	}
	if err := s.store.SetSelf(ctx, userID, personID); err != nil {
		return Person{}, err
	}
	return s.store.Get(ctx, userID, personID)
}

func (s *Service) ClearSelf(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	if err := s.store.ClearSelf(ctx, userID, personID); err != nil {
		return Person{}, err
	}
	return s.store.Get(ctx, userID, personID)
}

func (s *Service) SetRelationshipToYou(ctx context.Context, userID, personID uuid.UUID, relationship string) (Person, error) {
	relationship = strings.ToLower(strings.TrimSpace(relationship))
	p, err := s.store.Get(ctx, userID, personID)
	if err != nil {
		return Person{}, err
	}
	if relationship != "" && (!validRelationship(relationship) || !relationshipAllowedForGender(relationship, p.Gender) || p.IsSelf) {
		return Person{}, ErrInvalid
	}
	if err := s.store.SetRelationshipToYou(ctx, userID, personID, relationship); err != nil {
		return Person{}, err
	}
	return s.store.Get(ctx, userID, personID)
}
