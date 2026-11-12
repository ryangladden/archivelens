package discovery

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeWindowPurger struct {
	mu       sync.Mutex
	counts   []int64
	failures []error
	calls    []int
	after    func()
}

func (p *fakeWindowPurger) PurgeExpired(ctx context.Context, limit int) (int64, error) {
	p.mu.Lock()
	i := len(p.calls)
	p.calls = append(p.calls, limit)
	var count int64
	var err error
	if i < len(p.counts) {
		count = p.counts[i]
	}
	if i < len(p.failures) {
		err = p.failures[i]
	}
	p.mu.Unlock()
	if p.after != nil {
		p.after()
	}
	return count, err
}
func TestWindowCleanupBoundsCycleAndStopsAfterPartialBatch(t *testing.T) {
	full := &fakeWindowPurger{counts: make([]int64, 20)}
	for i := range full.counts {
		full.counts[i] = windowPurgeBatchSize
	}
	failures := []error{}
	runWindowCleanupCycle(context.Background(), full, func(err error) { failures = append(failures, err) })
	if len(full.calls) != maxWindowPurgeBatchesPerCycle || len(failures) != 0 {
		t.Fatal("cleanup exceeded batch budget", full.calls, failures)
	}
	for _, limit := range full.calls {
		if limit != windowPurgeBatchSize {
			t.Fatal("cleanup exceeded per-query budget", limit)
		}
	}
	partial := &fakeWindowPurger{counts: []int64{windowPurgeBatchSize, 3, windowPurgeBatchSize}}
	runWindowCleanupCycle(context.Background(), partial, func(err error) { failures = append(failures, err) })
	if len(partial.calls) != 2 || len(failures) != 0 {
		t.Fatal("partial batch did not end cycle", partial.calls, failures)
	}
}
func TestWindowCleanupReportsFailureWithoutBusyLoop(t *testing.T) {
	unavailable := errors.New("do not log raw dependency error")
	purger := &fakeWindowPurger{failures: []error{unavailable}}
	reported := []error{}
	runWindowCleanupCycle(context.Background(), purger, func(err error) { reported = append(reported, err) })
	if len(purger.calls) != 1 || len(reported) != 1 || !errors.Is(reported[0], unavailable) {
		t.Fatal("failure retried without interval or lost cause", purger.calls, reported)
	}
	purger = &fakeWindowPurger{counts: []int64{windowPurgeBatchSize + 1}}
	reported = nil
	runWindowCleanupCycle(context.Background(), purger, func(err error) { reported = append(reported, err) })
	if len(purger.calls) != 1 || len(reported) != 1 || !errors.Is(reported[0], errWindowPurgeCount) {
		t.Fatal("impossible purge count was ignored", purger.calls, reported)
	}
}
func TestWindowCleanupImmediatePassCancellationAndValidation(t *testing.T) {
	purger := &fakeWindowPurger{}
	for _, interval := range []time.Duration{0, time.Second, 2 * time.Hour} {
		if err := RunWindowCleanup(context.Background(), purger, interval, func(error) {}); !errors.Is(err, ErrInvalidCandidate) {
			t.Fatal("unsafe interval accepted", interval, err)
		}
	}
	if err := RunWindowCleanup(context.Background(), purger, time.Minute, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("no operational error reporter", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	purger.after = cancel
	calls := 0
	if err := RunWindowCleanup(ctx, purger, time.Minute, func(error) { calls++ }); err != nil || len(purger.calls) != 1 || calls != 0 {
		t.Fatal("cleanup did not run once immediately and stop at cancellation", err, purger.calls, calls)
	}
	if err := RunWindowCleanup(ctx, purger, time.Minute, func(error) {}); err != nil || len(purger.calls) != 1 {
		t.Fatal("cancelled loop performed another purge", err, purger.calls)
	}
}
