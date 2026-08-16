# Aegis

A distributed rate limiter and reverse proxy gateway, built from scratch in Go.

Design docs (start here):
- [RFC-001 — Requirements & System Design](docs/rfc-001-aegis-gateway.md)
- [RFC-002 — Architecture & Algorithm Selection](docs/rfc-002-architecture-algorithm-selection.md)

## Status

- [x] Phase 1 — Requirements & System Design
- [x] Phase 2 — Architecture & Algorithm Selection
- [x] Phase 3 — Local Work Environment Setup (bare reverse proxy, no rate limiting yet)
- [ ] Phase 4 — Implementation (rate limiter, dynamic config, resilience)
- [ ] Phase 5 — Testing (unit, integration, load)
- [ ] Phase 6 — Observability (metrics, tracing)
- [ ] Phase 7 — Deployment (CI/CD)

## Running locally

Requires Go 1.22+.

```bash
# start local dependencies (Redis + a demo backend to proxy against)
docker compose up -d

# run the gateway — proxies to the demo backend on :5000 by default
make run

# in another terminal
curl -i http://localhost:8080/healthz
curl -i http://localhost:8080/
```

Configuration is via environment variables (see `internal/config`):

| Variable             | Default                 |
|-----------------------|--------------------------|
| `AEGIS_LISTEN_ADDR`   | `:8080`                 |
| `AEGIS_BACKEND_URL`   | `http://localhost:5000` |

## Development

```bash
make build   # compile
make test    # unit tests, race detector, coverage
make lint    # golangci-lint (install: https://golangci-lint.run/usage/install/)
make fmt     # gofmt + goimports
```

## Project layout

```
cmd/aegis/        entrypoint
internal/proxy/    reverse proxy + load balancing
internal/ratelimit/ rate-limit algorithms (Phase 4)
internal/store/     Redis-backed counter store (Phase 4)
internal/config/    configuration + hot reload
internal/admin/     admin API for policies/backends (Phase 4)
internal/healthcheck/ backend health checking (Phase 4)
```

## Why this exists

Written up as a full SDLC exercise — see RFC-001 for the motivating problem
and RFC-002 for the algorithm/architecture decisions (Redis-backed, pluggable
token bucket + sliding window counter, Go, TLS-terminating).
