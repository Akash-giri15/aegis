package ratelimit_test

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YOUR_USERNAME/aegis/internal/ratelimit"
	"github.com/YOUR_USERNAME/aegis/internal/store"
)

func newTestStore(t *testing.T) store.Store {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "localhost:6379", 200*time.Millisecond)
	if err != nil {
		t.Skip("redis not reachable at localhost:6379 — run `make docker-up` first")
	}
	conn.Close()

	s := store.NewRedisStore("localhost:6379")
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func uniqueKey(t *testing.T) string {
	t.Helper()
	return "test:" + t.Name() + ":" + time.Now().Format("150405.000000000")
}

func TestTokenBucket_AllowsUpToCapacityThenDenies(t *testing.T) {
	s := newTestStore(t)
	limiter := ratelimit.NewTokenBucketLimiter(s)
	policy := ratelimit.Policy{Capacity: 3, RefillRate: 0, TTL: time.Minute}
	key := uniqueKey(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		d, err := limiter.Allow(ctx, key, policy)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !d.Allowed {
			t.Fatalf("request %d: expected allowed, got denied (remaining=%d)", i, d.Remaining)
		}
	}

	d, err := limiter.Allow(ctx, key, policy)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Allowed {
		t.Fatalf("expected 4th request to be denied — capacity was 3")
	}
}

func TestTokenBucket_RefillsOverTime(t *testing.T) {
	s := newTestStore(t)
	limiter := ratelimit.NewTokenBucketLimiter(s)
	// capacity 1, refill 10 tokens/sec -> ~100ms to earn back one token
	policy := ratelimit.Policy{Capacity: 1, RefillRate: 10, TTL: time.Minute}
	key := uniqueKey(t)
	ctx := context.Background()

	d, _ := limiter.Allow(ctx, key, policy)
	if !d.Allowed {
		t.Fatalf("expected first request to be allowed")
	}
	d, _ = limiter.Allow(ctx, key, policy)
	if d.Allowed {
		t.Fatalf("expected immediate second request to be denied — bucket just emptied")
	}

	time.Sleep(150 * time.Millisecond)

	d, _ = limiter.Allow(ctx, key, policy)
	if !d.Allowed {
		t.Fatalf("expected request to be allowed after the refill window")
	}
}

// TestTokenBucket_ConcurrentRequestsAreAtomic is the test that validates the
// actual design decision in RFC-002 section 4.5: fire far more concurrent
// requests than capacity allows, and confirm exactly `capacity` of them are
// admitted — not more, which is what a naive GET-then-SET implementation
// would allow under this exact race.
func TestTokenBucket_ConcurrentRequestsAreAtomic(t *testing.T) {
	s := newTestStore(t)
	limiter := ratelimit.NewTokenBucketLimiter(s)

	const capacity = 50
	const concurrency = 500

	policy := ratelimit.Policy{Capacity: capacity, RefillRate: 0, TTL: time.Minute}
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
		t.Fatalf("race condition detected: expected exactly %d requests allowed out of %d concurrent, got %d",
			capacity, concurrency, allowedCount)
	}
}
