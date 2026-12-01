package persons

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func (s *testStore) CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }

type testStore struct {
	allowedUser  uuid.UUID
	limit        int
	offset       int
	query        string
	role         string
	relationship string
	inverse      string
	people       map[uuid.UUID]Person
	createdInput Input
}

func (s *testStore) Create(_ context.Context, userID uuid.UUID, input Input) (Person, error) {
	if userID != s.allowedUser {
		return Person{}, ErrForbidden
	}
	s.createdInput = input
	return Person{ID: uuid.New()}, nil
}
func (s *testStore) List(_ context.Context, userID uuid.UUID, query string, limit, offset int) ([]Person, int, error) {
	if userID != s.allowedUser {
		return nil, 0, ErrForbidden
	}
	s.query, s.limit, s.offset = query, limit, offset
	return []Person{}, 41, nil
}

func TestListNormalizesSearchQuery(t *testing.T) {
	owner := uuid.New()
	store := &testStore{allowedUser: owner}
	service := NewService(store, nil, nil, 1)
	if _, err := service.List(context.Background(), owner, "  Ada Lovelace  ", 1, 20); err != nil {
		t.Fatal(err)
	}
	if store.query != "Ada Lovelace" {
		t.Fatalf("query = %q, want normalized name", store.query)
	}
}
func (s *testStore) Get(_ context.Context, userID, personID uuid.UUID) (Person, error) {
	if userID != s.allowedUser {
		return Person{}, ErrNotFound
	}
	if person, ok := s.people[personID]; ok {
		return person, nil
	}
	return Person{ID: personID, Gender: "unspecified"}, nil
}
func (s *testStore) SetSelf(_ context.Context, userID, personID uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	p := s.people[personID]
	p.IsSelf = true
	s.people[personID] = p
	return nil
}
func (s *testStore) ClearSelf(_ context.Context, userID, personID uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	p := s.people[personID]
	p.IsSelf = false
	s.people[personID] = p
	return nil
}
func (s *testStore) SetRelationshipToYou(_ context.Context, userID, personID uuid.UUID, value string) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	p := s.people[personID]
	p.RelationshipToYou = value
	s.people[personID] = p
	return nil
}
func (s *testStore) Update(_ context.Context, userID, _ uuid.UUID, _ Input) (Person, error) {
	if userID != s.allowedUser {
		return Person{}, ErrNotFound
	}
	return Person{}, nil
}
func (s *testStore) Delete(_ context.Context, userID, _ uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	return nil
}
func (s *testStore) PreparePortrait(_ context.Context, userID, _ uuid.UUID, _ string) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	return nil
}
func (s *testStore) CancelPortrait(_ context.Context, userID, personID uuid.UUID) (Person, error) {
	if userID != s.allowedUser {
		return Person{}, ErrNotFound
	}
	return Person{ID: personID, PortraitState: "created"}, nil
}
func (s *testStore) PortraitObjectKey(_ context.Context, userID, _ uuid.UUID, _ bool) (string, error) {
	if userID != s.allowedUser {
		return "", ErrNotFound
	}
	return "portrait", nil
}
func (s *testStore) CompletePortrait(_ context.Context, userID, _ uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrNotFound
	}
	return nil
}
func (s *testStore) AssociateDocument(_ context.Context, userID, _, _ uuid.UUID, role string) error {
	if userID != s.allowedUser {
		return ErrForbidden
	}
	s.role = role
	return nil
}
func (s *testStore) RemoveDocument(_ context.Context, userID, _, _ uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrForbidden
	}
	return nil
}
func (s *testStore) ListDocuments(_ context.Context, userID, _ uuid.UUID) ([]DocumentAssociation, error) {
	if userID != s.allowedUser {
		return nil, ErrNotFound
	}
	return []DocumentAssociation{}, nil
}
func (s *testStore) ListRelationships(_ context.Context, userID, _ uuid.UUID) ([]Relationship, error) {
	if userID != s.allowedUser {
		return nil, ErrNotFound
	}
	return []Relationship{}, nil
}
func (s *testStore) CreateRelationship(_ context.Context, userID, _, _ uuid.UUID, relationship, inverse string) error {
	if userID != s.allowedUser {
		return ErrForbidden
	}
	s.relationship = relationship
	s.inverse = inverse
	return nil
}
func (s *testStore) DeleteRelationship(_ context.Context, userID, _, _ uuid.UUID) error {
	if userID != s.allowedUser {
		return ErrForbidden
	}
	return nil
}

func TestCreateValidatesPersonAndPortrait(t *testing.T) {
	owner := uuid.New()
	service := NewService(&testStore{allowedUser: owner}, nil, nil, 1)
	valid := Input{FirstName: " Ada ", LastName: " Lovelace ", PortraitFilename: "portrait.webp", PortraitMIMEType: "image/webp"}
	if _, err := service.Create(context.Background(), owner, valid); err != nil {
		t.Fatalf("valid Person rejected: %v", err)
	}
	if _, err := service.Create(context.Background(), owner, Input{FirstName: "Grace"}); err != nil {
		t.Fatalf("Person without portrait rejected: %v", err)
	}
	for _, invalid := range []Input{
		{FirstName: "", PortraitFilename: "portrait.webp", PortraitMIMEType: "image/webp"},
		{FirstName: "Ada", PortraitFilename: "portrait.gif", PortraitMIMEType: "image/gif"},
		{FirstName: "Ada", PortraitFilename: "portrait.webp", PortraitMIMEType: "image/jpeg"},
	} {
		if _, err := service.Create(context.Background(), owner, invalid); err != ErrInvalid {
			t.Fatalf("invalid Person returned %v", err)
		}
	}
}

func TestCreateValidatesRelationshipToCurrentUser(t *testing.T) {
	owner := uuid.New()
	store := &testStore{allowedUser: owner}
	service := NewService(store, nil, nil, 1)
	if _, err := service.Create(context.Background(), owner, Input{FirstName: "Billy", Gender: "male", RelationshipToYou: " brother "}); err != nil {
		t.Fatal(err)
	}
	if store.createdInput.RelationshipToYou != "brother" {
		t.Fatalf("relationship = %q", store.createdInput.RelationshipToYou)
	}
	for _, relationship := range []string{"sister", "invented", "husband'); DROP TABLE persons; --"} {
		if _, err := service.Create(context.Background(), owner, Input{FirstName: "Billy", Gender: "male", RelationshipToYou: relationship}); err != ErrInvalid {
			t.Fatalf("relationship %q returned %v", relationship, err)
		}
	}
}

func TestListNormalizesPagination(t *testing.T) {
	owner := uuid.New()
	store := &testStore{allowedUser: owner}
	service := NewService(store, nil, nil, 1)
	page, err := service.List(context.Background(), owner, "", 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if store.limit != 20 || store.offset != 20 || page.TotalPages != 3 {
		t.Fatalf("unexpected pagination: store=%+v page=%+v", store, page)
	}
	if _, err = service.List(context.Background(), owner, "", -1, 25); err != nil {
		t.Fatal(err)
	}
	if store.limit != 20 || store.offset != 0 {
		t.Fatalf("invalid pagination not normalized: %+v", store)
	}
}

func TestDocumentRoleIsExclusiveAndValidated(t *testing.T) {
	owner := uuid.New()
	store := &testStore{allowedUser: owner}
	service := NewService(store, nil, nil, 1)
	for _, role := range []string{"author", "mention"} {
		if err := service.AssociateDocument(context.Background(), owner, uuid.New(), uuid.New(), role); err != nil {
			t.Fatalf("role %q rejected: %v", role, err)
		}
		if store.role != role {
			t.Fatalf("role not passed to store: %q", store.role)
		}
	}
	if err := service.AssociateDocument(context.Background(), owner, uuid.New(), uuid.New(), "both"); err != ErrInvalid {
		t.Fatalf("invalid role returned %v", err)
	}
}

func TestUnauthorizedUserCannotReadOrModifyPerson(t *testing.T) {
	owner := uuid.New()
	outsider := uuid.New()
	service := NewService(&testStore{allowedUser: owner}, nil, nil, 1)
	personID := uuid.New()
	if _, err := service.Get(context.Background(), outsider, personID); err != ErrNotFound {
		t.Fatalf("unauthorized read returned %v", err)
	}
	if _, err := service.Update(context.Background(), outsider, personID, Input{FirstName: "Ada"}); err != ErrNotFound {
		t.Fatalf("unauthorized update returned %v", err)
	}
	if _, err := service.CancelPortrait(context.Background(), outsider, personID); err != ErrNotFound {
		t.Fatalf("unauthorized portrait cancellation returned %v", err)
	}
	if err := service.AssociateDocument(context.Background(), outsider, personID, uuid.New(), "author"); err != ErrForbidden {
		t.Fatalf("unauthorized association returned %v", err)
	}
	if err := service.RemoveDocument(context.Background(), outsider, personID, uuid.New()); err != ErrForbidden {
		t.Fatalf("unauthorized association removal returned %v", err)
	}
	if err := service.CreateRelationship(context.Background(), outsider, personID, uuid.New(), "mother"); err != ErrNotFound {
		t.Fatalf("unauthorized relationship creation returned %v", err)
	}
}

func TestCancelPortraitReturnsPersonWithoutPortrait(t *testing.T) {
	owner, personID := uuid.New(), uuid.New()
	service := NewService(&testStore{allowedUser: owner}, nil, nil, 1)
	person, err := service.CancelPortrait(context.Background(), owner, personID)
	if err != nil {
		t.Fatal(err)
	}
	if person.ID != personID || person.PortraitState != "created" || person.PortraitFilename != "" {
		t.Fatalf("cancel portrait returned %+v", person)
	}
}

func TestCreateRelationshipUsesBothGendersAndRejectsMismatchedTerms(t *testing.T) {
	owner, husbandID, wifeID := uuid.New(), uuid.New(), uuid.New()
	store := &testStore{allowedUser: owner, people: map[uuid.UUID]Person{
		husbandID: {ID: husbandID, Gender: "male"},
		wifeID:    {ID: wifeID, Gender: "female"},
	}}
	service := NewService(store, nil, nil, 1)
	if err := service.CreateRelationship(context.Background(), owner, husbandID, wifeID, "wife"); err != nil {
		t.Fatalf("valid wife relationship rejected: %v", err)
	}
	if store.relationship != "wife" || store.inverse != "husband" {
		t.Fatalf("stored relationships = %q / %q, want wife / husband", store.relationship, store.inverse)
	}
	if err := service.CreateRelationship(context.Background(), owner, husbandID, wifeID, "husband"); err != ErrInvalid {
		t.Fatalf("male relationship for female related person error = %v, want ErrInvalid", err)
	}
	if err := service.CreateRelationship(context.Background(), owner, wifeID, husbandID, "husband"); err != nil {
		t.Fatalf("valid husband relationship rejected: %v", err)
	}
	if store.relationship != "husband" || store.inverse != "wife" {
		t.Fatalf("stored relationships = %q / %q, want husband / wife", store.relationship, store.inverse)
	}
}

func TestRelationshipUsesGenderedOrNeutralInverse(t *testing.T) {
	if got := inverseRelationship("mother", "female"); got != "daughter" {
		t.Fatalf("female child inverse = %q", got)
	}
	if got := inverseRelationship("mother", "male"); got != "son" {
		t.Fatalf("male child inverse = %q", got)
	}
	if got := inverseRelationship("mother", "unspecified"); got != "child" {
		t.Fatalf("unspecified child inverse = %q", got)
	}
	if got := inverseRelationship("brother", "female"); got != "sister" {
		t.Fatalf("gendered sibling inverse = %q", got)
	}
}
