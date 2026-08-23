// Package store abstracts the shared counter backend that rate limiters use
// to coordinate across gateway nodes.
//
// Per RFC-002 sections 5-6: this interface exists specifically so the
// running implementation (a single Redis instance, for this project) can
// later be swapped for a Sentinel- or Cluster-aware client without any
// changes to internal/ratelimit or internal/proxy.
package store

import "context"

// Script is an atomically-executable script. For the Redis implementation
// this wraps a Lua script; the interface itself makes no assumption about
// *how* atomicity is achieved, only that it is guaranteed.
type Script struct {
	Source string
}

// Store is the minimal set of operations a Limiter needs from a shared
// counter backend.
type Store interface {
	// Eval atomically executes script against keys/args and returns its
	// result. Implementations MUST guarantee no interleaving between
	// concurrent callers — this is what prevents the double-admit race
	// described in RFC-002 section 4.5.
	Eval(ctx context.Context, script Script, keys []string, args ...interface{}) (interface{}, error)

	// Close releases any underlying connections.
	Close() error
}
