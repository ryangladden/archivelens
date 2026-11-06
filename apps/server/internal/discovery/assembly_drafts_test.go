package discovery

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"testing"
	"time"
)

type assemblyMemoryStore struct {
	values map[[2]uuid.UUID][]byte
	fail   error
}

func (s *assemblyMemoryStore) Create(_ context.Context, u, id uuid.UUID, data []byte) error {
	if s.fail != nil {
		return s.fail
	}
	if s.values == nil {
		s.values = map[[2]uuid.UUID][]byte{}
	}
	s.values[[2]uuid.UUID{u, id}] = append([]byte(nil), data...)
	return nil
}
func (s *assemblyMemoryStore) Get(_ context.Context, u, id uuid.UUID) ([]byte, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	value, ok := s.values[[2]uuid.UUID{u, id}]
	if !ok {
		return nil, ErrAssemblyDraftNotFound
	}
	return value, nil
}
func (s *assemblyMemoryStore) List(_ context.Context, u uuid.UUID, before *time.Time, beforeID uuid.UUID, limit int) ([]AssemblyDraftSummary, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	result := []AssemblyDraftSummary{}
	for key := range s.values {
		if key[0] == u {
			result = append(result, AssemblyDraftSummary{ID: key[1], CreatedAt: time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC)})
		}
	}
	return result, nil
}

func (s *assemblyMemoryStore) Delete(_ context.Context, u, id uuid.UUID) (bool, error) {
	if s.fail != nil {
		return false, s.fail
	}
	key := [2]uuid.UUID{u, id}
	_, ok := s.values[key]
	delete(s.values, key)
	return ok, nil
}

func TestSavedAssemblyIsPrivateFrozenAndRechecksEveryOpen(t *testing.T) {
	user, other, id := uuid.New(), uuid.New(), uuid.New()
	people := &personStub{people: map[string][]uuid.UUID{"Ada": {id}}}
	store := &assemblyMemoryStore{}
	day := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
	s := Service{Parser: &parserStub{}, Persons: people, Drafts: store, Now: func() time.Time { return day }}
	input := assembledFixture(id)
	saved, err := s.SaveAssembly(context.Background(), user, input)
	if err != nil || saved.ID == uuid.Nil || saved.Review.SearchReady || len(store.values) != 1 {
		t.Fatal("private review draft was not saved", err)
	}
	day = day.AddDate(0, 0, 1)
	opened, err := s.OpenAssembly(context.Background(), user, saved.ID)
	if err != nil || opened.Input.ReferenceDate != "2026-11-06" || opened.Input.Author.PersonID != id.String() || opened.Review.SearchReady ||
		opened.Review.CriterionCoverage != "unverified" {
		t.Fatal("saved draft changed date or bypassed revalidation", err)
	}
	if _, err := s.OpenAssembly(context.Background(), other, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("another user opened private review")
	}
	if err := s.DeleteAssembly(context.Background(), other, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("another user deleted private review")
	}
	people.people["Ada"] = nil
	if value, err := s.OpenAssembly(context.Background(), user, saved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) || value.Input.Author != nil {
		t.Fatal("revoked identity leaked from saved draft")
	}
	people.people["Ada"] = []uuid.UUID{id}
	store.values[[2]uuid.UUID{user, saved.ID}] = []byte(`{"query":"private"}`)
	if _, err := s.OpenAssembly(context.Background(), user, saved.ID); !errors.Is(err, ErrAssemblyDraftRequiresReview) {
		t.Fatal("corrupt stored payload was trusted")
	}
	if err := s.DeleteAssembly(context.Background(), user, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenAssembly(context.Background(), user, saved.ID); !errors.Is(err, ErrAssemblyDraftNotFound) {
		t.Fatal("deleted draft remained readable")
	}
	if _, err := s.SaveAssembly(context.Background(), user, input); !errors.Is(err, ErrStaleDateReview) {
		t.Fatal("new draft saved with yesterday's reference")
	}
}

func TestRelationshipOnlyDraftReopensWithoutPersonLookup(t *testing.T) {
	user := uuid.New()
	people := &personStub{}
	service := Service{Parser: &parserStub{}, Persons: people, Drafts: &assemblyMemoryStore{},
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	input := assembledFixture(uuid.New())
	input.Author = &ReviewedPerson{RelationshipToUser: []string{"family member"}}
	saved, err := service.SaveAssembly(context.Background(), user, input)
	if err != nil || saved.Review.SearchReady {
		t.Fatal("relationship-only intent could not be saved safely", err)
	}
	opened, err := service.OpenAssembly(context.Background(), user, saved.ID)
	if err != nil || opened.Input.Author.PersonID != "" || opened.Input.Author.Name != "" ||
		len(people.selected) != 0 || opened.Review.SearchReady {
		t.Fatal("opening relationship-only intent invented an identity", err)
	}
}

func TestSavedRelativeDateUsesFrozenReferenceOnReopen(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	day := time.Date(2026, time.November, 6, 23, 59, 0, 0, time.UTC)
	service := Service{Parser: &parserStub{}, Persons: &personStub{people: map[string][]uuid.UUID{"Ada": {id}}},
		Drafts: &assemblyMemoryStore{}, Now: func() time.Time { return day }}
	input := assembledFixture(id)
	input.Query = "letters by Ada from last month"
	input.Date = &ReviewedDate{Phrase: "last month"}
	input.Decisions[3].Status = "selected"
	saved, err := service.SaveAssembly(context.Background(), user, input)
	if err != nil || saved.Review.ReviewedRelativeDate == nil ||
		saved.Review.ReviewedRelativeDate.CalendarPeriod != "2026-10" || saved.Review.SearchReady {
		t.Fatal("accepted relative phrase was not derived from captured UTC reference", err)
	}
	day = day.Add(2 * time.Minute)
	opened, err := service.OpenAssembly(context.Background(), user, saved.ID)
	if err != nil || opened.Review.ReviewedRelativeDate == nil ||
		opened.Review.ReviewedRelativeDate.CalendarPeriod != "2026-10" ||
		opened.Review.ReviewedRelativeDate.ReferenceDate != "2026-11-06" || opened.Review.SearchReady {
		t.Fatal("relative phrase was silently reinterpreted after midnight", err)
	}
	for _, change := range []func(*AssemblyRequest){
		func(r *AssemblyRequest) { r.Date.Before = "2026-01-01" },
		func(r *AssemblyRequest) { r.Date.Hard = boolPointer(true) },
		func(r *AssemblyRequest) { r.Date.Phrase = "last winter" },
		func(r *AssemblyRequest) { r.Query = "letters by Ada" },
	} {
		candidate := input
		date := *input.Date
		candidate.Date = &date
		change(&candidate)
		if !errors.Is(ValidateAssembly(candidate), ErrInvalidAssembly) {
			t.Fatal("unquoted/ambiguous relative date or injected bound was accepted")
		}
	}
}

func TestDraftInfrastructureErrorNeverBecomesMissingReview(t *testing.T) {
	user, id := uuid.New(), uuid.New()
	outage := errors.New("private database failure")
	store := &assemblyMemoryStore{fail: outage}
	s := Service{Parser: &parserStub{}, Persons: &personStub{people: map[string][]uuid.UUID{"Ada": {id}}}, Drafts: store,
		Now: func() time.Time { return time.Date(2026, time.November, 6, 0, 0, 0, 0, time.UTC) }}
	if _, err := s.SaveAssembly(context.Background(), user, assembledFixture(id)); !errors.Is(err, outage) {
		t.Fatal("storage outage mislabeled as invalid draft")
	}
	if _, err := s.OpenAssembly(context.Background(), user, uuid.New()); !errors.Is(err, outage) {
		t.Fatal("read outage mislabeled as not found")
	}
	if err := s.DeleteAssembly(context.Background(), user, uuid.New()); !errors.Is(err, outage) {
		t.Fatal("delete outage mislabeled as not found")
	}
}
