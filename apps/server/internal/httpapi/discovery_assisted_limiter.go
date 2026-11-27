package httpapi

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

var ErrAssistedSuggestionBudget = errors.New("Discovery criteria suggestion budget exhausted")

type assistedSuggestionLimiter struct {
	mu       sync.Mutex
	active   chan struct{}
	requests map[uuid.UUID][]time.Time
	now      func() time.Time
}

func newAssistedSuggestionLimiter() *assistedSuggestionLimiter {
	return &assistedSuggestionLimiter{
		active: make(chan struct{}, 2), requests: map[uuid.UUID][]time.Time{}, now: time.Now,
	}
}

func (l *assistedSuggestionLimiter) acquire(userID uuid.UUID) (func(), error) {
	l.mu.Lock()
	now := l.now()
	cutoff := now.Add(-time.Minute)
	for id, timestamps := range l.requests {
		retained := timestamps[:0]
		for _, stamp := range timestamps {
			if stamp.After(cutoff) {
				retained = append(retained, stamp)
			}
		}
		if len(retained) == 0 {
			delete(l.requests, id)
		} else {
			l.requests[id] = retained
		}
	}
	if len(l.requests) >= 10000 && len(l.requests[userID]) == 0 {
		l.mu.Unlock()
		return nil, ErrAssistedSuggestionBudget
	}
	if len(l.requests[userID]) >= 3 {
		l.mu.Unlock()
		return nil, ErrAssistedSuggestionBudget
	}
	l.requests[userID] = append(l.requests[userID], now)
	l.mu.Unlock()

	select {
	case l.active <- struct{}{}:
		return func() { <-l.active }, nil
	default:
		return nil, ErrAssistedSuggestionBudget
	}
}
