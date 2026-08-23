package ratelimit

import (
	"context"
	_ "embed"
	"time"

	"github.com/YOUR_USERNAME/aegis/internal/store"
)

//go:embed scripts/token_bucket.lua
var tokenBucketSource string

var tokenBucketScript = store.Script{Source: tokenBucketSource}

// TokenBucketLimiter implements Limiter using the token bucket algorithm,
// backed by an atomic Redis Lua script (RFC-002 sections 4.2, 4.5).
type TokenBucketLimiter struct {
	store store.Store
}

func NewTokenBucketLimiter(s store.Store) *TokenBucketLimiter {
	return &TokenBucketLimiter{store: s}
}

func (l *TokenBucketLimiter) Allow(ctx context.Context, key string, policy Policy) (Decision, error) {
	now := float64(time.Now().UnixNano()) / 1e9

	res, err := l.store.Eval(ctx, tokenBucketScript, []string{key},
		policy.Capacity,
		policy.RefillRate,
		now,
		1, // tokens requested by this call — extend Policy if variable-cost requests are ever needed
		int64(policy.TTL.Seconds()),
	)
	if err != nil {
		// Deliberate decision, not an oversight: if the store is
		// unreachable, we fail OPEN — let the request through rather than
		// take the whole gateway down over a rate-limit check. RFC-002
		// section 9 flags this as an accepted risk for this project's
		// scope; Milestone 6 revisits it (e.g. circuit-breaking so a dead
		// Redis doesn't add latency to every request via repeated
		// timeouts).
		return Decision{Allowed: true, Remaining: policy.Capacity}, err
	}

	row, ok := res.([]interface{})
	if !ok || len(row) < 2 {
		return Decision{Allowed: true, Remaining: policy.Capacity}, nil
	}

	allowed, _ := row[0].(int64)
	remaining, _ := row[1].(int64)

	return Decision{
		Allowed:   allowed == 1,
		Remaining: remaining,
		ResetAt:   time.Now().Add(policy.TTL),
	}, nil
}
