package discovery

import (
	"context"
	"errors"
	"time"
)

var errWindowPurgeCount = errors.New("invalid Discovery window cleanup count")

const (
	windowPurgeBatchSize          = 100
	maxWindowPurgeBatchesPerCycle = 10
	windowPurgeTimeout            = 10 * time.Second
)

// WindowPurger is only the bounded deletion contract; it does not need the
// cursor HMAC key or query, Person or document contents.
type WindowPurger interface {
	PurgeExpired(context.Context, int) (int64, error)
}

// RunWindowCleanup is an opt-in, cancellation-aware maintenance loop. It
// deletes at most 1000 expired windows per cycle, including cascading items
// and token hashes, with an immediate first pass and no busy-loop on failure.
// Access expiry is independently enforced by window lookup at 15 minutes.
// report must emit only safe operational diagnostics; never log raw errors.
func RunWindowCleanup(ctx context.Context, purger WindowPurger, interval time.Duration, report func(error)) error {
	if ctx == nil || purger == nil || report == nil || interval < time.Minute || interval > time.Hour {
		return ErrInvalidCandidate
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		runWindowCleanupCycle(ctx, purger, report)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func runWindowCleanupCycle(ctx context.Context, purger WindowPurger, report func(error)) {
	for batch := 0; batch < maxWindowPurgeBatchesPerCycle; batch++ {
		if ctx.Err() != nil {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, windowPurgeTimeout)
		removed, err := purger.PurgeExpired(callCtx, windowPurgeBatchSize)
		cancel()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				report(err)
			}
			return
		}
		if removed < 0 || removed > windowPurgeBatchSize {
			report(errWindowPurgeCount)
			return
		}
		if removed < windowPurgeBatchSize {
			return
		}
	}
}
