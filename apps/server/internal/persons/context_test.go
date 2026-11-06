package persons

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPrivatePersonContextRequiresExplicitAccessibleIdentityAndValidRelationship(t *testing.T) {
	ctx := context.Background()
	user, other, id := uuid.New(), uuid.New(), uuid.New()
	store := &testStore{allowedUser: user, people: map[uuid.UUID]Person{id: {ID: id, Gender: "female"}}}
	service := NewService(store, nil, nil, 1)
	if _, err := service.SetSelf(ctx, other, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other user set identity: %v", err)
	}
	if _, err := service.SetRelationshipToYou(ctx, user, id, "self"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("self accepted as relationship: %v", err)
	}
	if _, err := service.SetRelationshipToYou(ctx, user, id, "husband"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incompatible relationship accepted: %v", err)
	}
	direct, err := service.SetRelationshipToYou(ctx, user, id, "wife")
	if err != nil || direct.RelationshipToYou != "wife" {
		t.Fatalf("direct relationship: %v %+v", err, direct)
	}
	if _, err := service.SetSelf(ctx, user, id); !errors.Is(err, ErrInvalid) {
		t.Fatalf("self accepted with conflicting direct relationship: %v", err)
	}
	if _, err := service.SetRelationshipToYou(ctx, user, id, ""); err != nil {
		t.Fatal(err)
	}
	self, err := service.SetSelf(ctx, user, id)
	if err != nil || !self.IsSelf {
		t.Fatalf("self not recorded: %v %+v", err, self)
	}
	if _, err := service.SetRelationshipToYou(ctx, user, id, "wife"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("direct relationship accepted while self: %v", err)
	}
	cleared, err := service.ClearSelf(ctx, user, id)
	if err != nil || cleared.IsSelf {
		t.Fatalf("self not cleared: %v %+v", err, cleared)
	}
}
