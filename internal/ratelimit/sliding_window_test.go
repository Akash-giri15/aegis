package ratelimit_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YOUR_USERNAME/aegis/internal/ratelimit"
)

func TestSlidingWindow_AllowsUpToLimitThenDenies(t *testing.T) {
	s := newTestStore(t)
	fixedNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limiter := ratelimit.NewSlidingWindowLimiter(s, ratelimit.WithClock(func() time.Time { return fixedNow }))

	policy := ratelimit.Policy{Capacity: 5, Window: time.Second, TTL: time.Minute}
	key := uniqueKey(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		d, err := limiter.Allow(ctx, key, policy)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !d.Allowed {
			t.Fatalf("request %d: expected allowed, got denied", i)
		}
	}

	d, err := limiter.Allow(ctx, key, policy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Allowed {
		t.Fatalf("expected the 6th request within the same window to be denied")
	}
}

// TestSlidingWindow_SmoothsAcrossWindowBoundary validates the actual reason
// this algorithm exists instead of a plain Fixed Window Counter: crossing a
// window boundary must NOT reset the count to zero. A naive Fixed Window
// Counter would grant a full fresh burst the instant the window rolls
// over; Sliding Window Counter should still be constrained by a weighted
// fraction of the previous window's count.
func TestSlidingWindow_SmoothsAcrossWindowBoundary(t *testing.T) {
	s := newTestStore(t)

	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // exact window boundary
	limiter := ratelimit.NewSlidingWindowLimiter(s, ratelimit.WithClock(func() time.Time { return clock }))

	policy := ratelimit.Policy{Capacity: 10, Window: time.Second, TTL: time.Minute}
	key := uniqueKey(t)
	ctx := context.Background()

	// 900ms into the window: fill it to capacity.
	clock = clock.Add(900 * time.Millisecond)
	for i := 0; i < 10; i++ {
		d, err := limiter.Allow(ctx, key, policy)
		if err != nil || !d.Allowed {
			t.Fatalf("request %d should have been allowed (err=%v)", i, err)
		}
	}

	// Cross into the next window, 100ms past the boundary -> 10% into the
	// new window, so 90% of the previous window's count still counts
	// against us.
	clock = clock.Add(200 * time.Millisecond)

	d, err := limiter.Allow(ctx, key, policy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !d.Allowed {
		t.Fatalf("expected exactly one request to be allowed just after the boundary (estimated ~9/10)")
	}

	d, err = limiter.Allow(ctx, key, policy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Allowed {
		t.Fatalf("a naive Fixed Window Counter would allow a fresh burst of 10 here — " +
			"Sliding Window Counter should still be constrained by the prior window's weight, so this must be denied")
	}
}

func TestSlidingWindow_ConcurrentRequestsAreAtomic(t *testing.T) {
	s := newTestStore(t)
	fixedNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(100 * time.Millisecond) // safely mid-window
	limiter := ratelimit.NewSlidingWindowLimiter(s, ratelimit.WithClock(func() time.Time { return fixedNow }))

	const capacity = 50
	const concurrency = 500
	policy := ratelimit.Policy{Capacity: capacity, Window: time.Second, TTL: time.Minute}
	key := uniqueKey(t)

	var allowedCount int64
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			d, err := limiter.Allow(context.Background(), key, policy)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			if d.Allowed {
				atomic.AddInt64(&allowedCount, 1)
			}
		}()
	}
	wg.Wait()

	if allowedCount != capacity {
		t.Fatalf("race condition detected: expected exactly %d allowed out of %d concurrent, got %d",
			capacity, concurrency, allowedCount)
	}
}
