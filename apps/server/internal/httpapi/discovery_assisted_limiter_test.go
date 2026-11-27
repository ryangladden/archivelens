package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAssistedSuggestionLimiterPerUserAndConcurrencyBudgets(t *testing.T) {
	limiter := newAssistedSuggestionLimiter()
	now := time.Date(2026, time.February, 3, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	user := uuid.New()
	first, err := limiter.acquire(user)
	if err != nil {
		t.Fatal(err)
	}
	second, err := limiter.acquire(user)
	if err != nil {
		t.Fatal(err)
	}
	other, err := limiter.acquire(uuid.New())
	if err == nil {
		other()
		t.Fatal("per-process active-work budget was not enforced")
	}
	first()
	third, err := limiter.acquire(user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := limiter.acquire(user); err == nil {
		t.Fatal("three-per-minute user rate budget was not enforced")
	}
	second()
	third()
	now = now.Add(time.Minute + time.Nanosecond)
	release, err := limiter.acquire(user)
	if err != nil {
		t.Fatalf("expired user rate budget was not pruned: %v", err)
	}
	release()
}
