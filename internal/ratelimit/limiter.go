// Package ratelimit contains the pluggable rate-limiting algorithms
// (RFC-002 section 4). Each implementation is backed by a store.Store and
// performs its check-and-decrement atomically, server-side.
package ratelimit

import (
	"context"
	"time"
)

// Policy configures a single rate limit. Which Limiter implementation a
// Policy is evaluated against is a config-time decision (RFC-002 section
// 4.1) — this struct itself is algorithm-agnostic.
type Policy struct {
	// Capacity is the maximum burst — the bucket size for Token Bucket,
	// or the window limit for Sliding Window Counter.
	Capacity int64
	// RefillRate is the sustained rate, in tokens (or requests) per
	// second. Used by Token Bucket only.
	RefillRate float64
	// Window is the fixed window size (e.g. one minute). Used by Sliding
	// Window Counter only.
	Window time.Duration
	// TTL is how long an idle key survives in the store before it's
	// evicted (RFC-002 section 5) — prevents unbounded key growth for
	// clients that stop sending traffic.
	TTL time.Duration
}

// Decision is the result of a single rate-limit check.
type Decision struct {
	Allowed   bool
	Remaining int64
	// ResetAt is approximate for algorithms like Token Bucket, which have
	// no hard reset instant (tokens refill continuously) — treat it as
	// "roughly when this counter would be considered idle," not a precise
	// deadline.
	ResetAt time.Time
}

// Limiter is the interface every rate-limiting algorithm implements.
type Limiter interface {
	Allow(ctx context.Context, key string, policy Policy) (Decision, error)
}
