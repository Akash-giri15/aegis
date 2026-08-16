// Package proxy contains Aegis's reverse-proxy core.
//
// Phase 3 scope: a single-backend passthrough proxy, stdlib only, so we can
// prove the toolchain and dev loop work end-to-end. Phase 4 replaces the
// single backend with a health-checked pool and a load-balancing strategy
// (RFC-001 FR5, FR6), and wraps this handler with the rate limiter.
package proxy

import (
	"net/http"
	"net/http/httputil"
	"net/url"
)

// NewSingleBackend returns a reverse proxy that forwards every request to
// the given backend URL unmodified. This is intentionally the simplest
// possible implementation — a placeholder for the load-balanced pool that
// replaces it in Phase 4.
func NewSingleBackend(backendURL string) (http.Handler, error) {
	target, err := url.Parse(backendURL)
	if err != nil {
		return nil, err
	}
	return httputil.NewSingleHostReverseProxy(target), nil
}
