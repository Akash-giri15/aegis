package ratelimit

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/YOUR_USERNAME/aegis/internal/store"
)

//go:embed scripts/sliding_window.lua
var slidingWindowSource string

var slidingWindowScript = store.Script{Source: slidingWindowSource}

// SlidingWindowLimiter implements Limiter using the sliding window counter
// algorithm (RFC-002 section 4.3).
type SlidingWindowLimiter struct {
	store store.Store
	now   func() time.Time
}

// SlidingWindowOption configures a SlidingWindowLimiter.
type SlidingWindowOption func(*SlidingWindowLimiter)

// WithClock overrides the time source. Exists so tests can control window
// boundaries precisely instead of racing the wall clock with time.Sleep —
// see sliding_window_test.go for why that matters here specifically.
func WithClock(now func() time.Time) SlidingWindowOption {
	return func(l *SlidingWindowLimiter) { l.now = now }
}

func NewSlidingWindowLimiter(s store.Store, opts ...SlidingWindowOption) *SlidingWindowLimiter {
	l := &SlidingWindowLimiter{store: s, now: time.Now}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

func (l *SlidingWindowLimiter) Allow(ctx context.Context, key string, policy Policy) (Decision, error) {
	windowSeconds := policy.Window.Seconds()
	if windowSeconds <= 0 {
		windowSeconds = 60 // sane default so a zero-value Policy doesn't divide by zero
	}

	now := l.now()
	nowSeconds := float64(now.UnixNano()) / 1e9
	currWindowID := int64(nowSeconds / windowSeconds)
	prevWindowID := currWindowID - 1

	elapsedIntoWindow := nowSeconds - float64(currWindowID)*windowSeconds
	elapsedFraction := elapsedIntoWindow / windowSeconds

	// {key} hashtag so both windows for the same client hash to the same
	// Redis Cluster slot -- required for a script touching two keys to be
	// routable at all in a clustered deployment (irrelevant on the single
	// instance this project runs, but free to get right now).
	currKey := fmt.Sprintf("{%s}:%d", key, currWindowID)
	prevKey := fmt.Sprintf("{%s}:%d", key, prevWindowID)

	ttl := int64(windowSeconds*2) + 1 // must outlive being read as "previous" by the next window

	res, err := l.store.Eval(ctx, slidingWindowScript,
		[]string{currKey, prevKey},
		policy.Capacity,
		elapsedFraction,
		1, // requested — see TokenBucketLimiter for the same simplification
		ttl,
	)
	if err != nil {
		// Same fail-open rationale as TokenBucketLimiter.Allow.
		return Decision{Allowed: true, Remaining: policy.Capacity}, err
	}

	row, ok := res.([]interface{})
	if !ok || len(row) < 2 {
		return Decision{Allowed: true, Remaining: policy.Capacity}, nil
	}

	allowed, _ := row[0].(int64)
	remaining, _ := row[1].(int64)

	// Unlike Token Bucket, this algorithm has a real reset instant — the
	// end of the current fixed window — not an approximation.
	windowEnd := time.Unix(int64((float64(currWindowID)+1)*windowSeconds), 0)

	return Decision{
		Allowed:   allowed == 1,
		Remaining: remaining,
		ResetAt:   windowEnd,
	}, nil
}
