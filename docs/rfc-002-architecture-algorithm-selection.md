# RFC-002: Aegis — Architecture & Algorithm Selection

| | |
|---|---|
| **Status** | Draft v0.1 — resolves RFC-001 §14 |
| **Author** | Engineering Team (Principal Eng facilitating) |
| **Depends on** | RFC-001 (Requirements & System Design) |
| **Last updated** | 2026-08-17 |

## 1. Decisions Locked In

| # | Question | Decision | Rationale |
|---|---|---|---|
| 1 | Counter storage | **Redis** | Atomic ops via Lua/`EVAL`, sub-ms latency, and it's the industry-standard answer here — you'll be expected to know it cold in interviews. |
| 2 | Algorithm | **Pluggable** via a `Limiter` interface. Ship **Token Bucket** (primary) + **Sliding Window Counter** (secondary) fully; document **GCRA** as an extension point. | Gives you a real Strategy-pattern implementation to talk about, and two genuinely different algorithms to compare in an interview, without scope-creeping into building four. |
| 3 | Language | **Go** | Confirmed — fits the concurrency model (goroutines per connection), has a strong `net/http` reverse proxy primitive (`httputil.ReverseProxy`) to build on top of, and is the default choice for this class of system at most companies. |
| 4 | TLS | **Terminate at the gateway** | Simplest mental model, and it's the layer where you'd naturally want to inspect/rate-limit before decrypting is irrelevant here since we need to see the request. |
| 5 | Multi-region | **Deferred, but designed-for.** See §8. | Building real multi-region consensus is a multi-quarter problem at a real company. For this project, the right move is architecting so it's not a rewrite later, and documenting the path — that's a strong interview answer in itself. |

## 2. Scope Calibration: This Is a Resume Project

Worth saying explicitly: the goal is a **small number of things built deeply and correctly**,
not a shallow implementation of every distributed-systems concept. Concretely, that means:

- Two algorithms, fully implemented, correctly tested, benchmarked against each other. Not four
  algorithms half-implemented.
- Single Redis instance for the running system — but the code depends on a `Store` **interface**,
  not a concrete Redis client, so "how would you make this HA" is a design-discussion answer
  ("swap the implementation, no proxy/algorithm code changes"), not a missing feature.
- Multi-region is a **documented recommendation**, not running code. Saying "I designed for this
  and here's exactly how I'd extend it" is a legitimate, common, and honest answer to a systems
  design interview question — and it's the true story at basically every company for at least
  one such deferred problem.

## 3. Component Architecture

```
aegis/
  cmd/aegis/            # main.go — wiring, flag/config parsing, server startup
  internal/
    proxy/               # reverse proxy + load-balancing over backend pool
    ratelimit/           # Limiter interface + implementations
      limiter.go          #   interface + Decision type
      token_bucket.go      #   Lua-backed token bucket
      sliding_window.go    #   Lua-backed sliding window counter
      scripts/             #   embedded .lua files
    store/                # Store interface + Redis implementation
    config/               # policy definitions + hot-reload
    admin/                # admin HTTP API (policies, backends, health)
    healthcheck/          # active backend health checking
  test/                  # integration tests
```

This layout is what we'll scaffold in Phase 3 — the package boundaries above map directly onto
Go modules, so decide now if anything here feels wrong, because restructuring later is annoying.

## 4. Rate-Limiting Algorithm Design

### 4.1 The interface (Strategy pattern)

```go
type Decision struct {
    Allowed   bool
    Remaining int64
    ResetAt   time.Time
}

type Limiter interface {
    Allow(ctx context.Context, key string, policy Policy) (Decision, error)
}
```

Each policy (per-route config) specifies *which* `Limiter` implementation to use. This is what
makes algorithms "switchable" per your answer to #2 — a config change, not a code change.

### 4.2 Token Bucket (primary)

Each key tracks `tokens` (float) and `last_refill_ts`. Bucket capacity = burst allowance;
refill rate = sustained rate (tokens/sec).

On each request:
```
elapsed      = now - last_refill_ts
tokens       = min(capacity, tokens + elapsed * refill_rate)
if tokens >= 1:
    tokens -= 1        →  ALLOW
else:
    →  DENY
```

**Why it's the primary algorithm:** it naturally expresses "sustained rate + burst allowance"
(FR3 from RFC-001), it's the algorithm Stripe and AWS both use publicly-documented versions of,
and it's the one most interviewers will expect you to be able to derive on a whiteboard.

### 4.3 Sliding Window Counter (secondary)

Approximates a true sliding window without storing per-request timestamps (that's the *Sliding
Window Log* variant — accurate but memory-heavy, not what we're building):

```
estimated_count = prev_window_count * (1 - elapsed_fraction_into_current_window)
                   + curr_window_count
```

**Why include a second algorithm at all:** it gives you a real, defensible comparison to
articulate — token bucket allows bursts by design, sliding window counter smooths them out. Being
able to explain *when you'd pick one over the other* is worth more on a resume than a third
algorithm nobody asks you to compare.

### 4.4 GCRA — documented extension, not built for v1

Generic Cell Rate Algorithm expresses the same behavior as token bucket using a single stored
timestamp (`TAT`, theoretical arrival time) instead of a token count — meaningfully less memory
per key. Worth a paragraph in your README as "the interface supports adding this; here's the
math" — a real production system (Stripe's public rate limiter writeup) does exactly this. Don't
build it unless the first two are done, tested, and benchmarked.

### 4.5 Why this must be a Lua script, not two Redis calls

If you do `GET tokens` then `SET tokens` as two separate round trips, two gateway nodes can both
read `tokens=1` before either writes, and both decide ALLOW — a classic check-then-act race. Redis
executes Lua scripts atomically (single-threaded, no interleaving), so the read-compute-write
happens as one indivisible operation server-side regardless of how many gateway nodes are calling
it concurrently. This is the crux of why "distributed" rate limiting is harder than "in-process"
rate limiting, and it's a great thing to be able to explain clearly in an interview.

## 5. Redis Data Model

- Key: `ratelimit:{policy_id}:{client_key}`
- Value: `HASH { tokens: float, ts: int64 }` (token bucket) or equivalent fields for sliding window
- **TTL** set to slightly longer than the policy's window — so Redis auto-evicts counters for
  clients that have gone idle, instead of accumulating unbounded keys forever. Small detail, but
  it's the kind of thing that separates "works in a demo" from "wouldn't fall over in production,"
  and reviewers notice it.

## 6. Redis Deployment (Demo Scope vs. Production Reality)

Run a single Redis instance via `docker-compose` for the running project. Because `store.Store`
is an interface, the honest and correct answer to "what about Redis going down" is: swap in a
Sentinel- or Cluster-aware client behind the same interface — no changes to `ratelimit/` or
`proxy/`. Say this explicitly in the README rather than leaving it implicit.

## 7. TLS Termination

Gateway terminates TLS using Go's standard `net/http` + `ListenAndServeTLS`. For local dev, a
self-signed cert (`mkcert` is the least painful way to generate one that your browser won't fight
you about). Note for the README: production deployments would automate issuance (ACME /
cert-manager) — worth a sentence, not worth building for a resume project.

## 8. Multi-Region: Recommendation

Don't build this. Do design for it and document it — three tiers, increasing in complexity,
so you can speak to the tradeoffs:

| Tier | Approach | Tradeoff |
|---|---|---|
| **1 — Static partition** | Each region gets `global_limit / num_regions` as its local limit, enforced independently, no cross-region calls | Simple, no new infra — but wastes quota if traffic is uneven across regions |
| **2 — Async reconciliation** | Each region counts locally; usage deltas are periodically shipped to other regions (pub/sub or a queue) to loosely true-up | Better fairness, still simple mentally, but eventually-consistent and adds a background sync process |
| **3 — Global CRDT counters** | PN-Counters gossiped between regions, or an active-active store (Redis Enterprise CRDBs, DynamoDB Global Tables) | Most accurate, but real distributed-systems complexity — this is what you'd reach for only once Tier 1/2 demonstrably aren't good enough |

**Recommendation:** document all three in the README as "Future Work," and if you have spare
time at the end of the project (not before core functionality + tests + observability are done),
Tier 1 is a legitimate, small, honest stretch goal — a few hours of work, and it's real running
code rather than just a paragraph.

## 9. Risks Introduced by These Decisions

- **Redis is a SPOF in the demo topology.** Accepted and documented (§6) rather than solved —
  solving it is out of scope for a single-instance resume project.
- **Lua scripts run single-threaded on Redis**, so a very hot key could add latency for everyone
  sharing that Redis instance. Not a real concern at our target scale (§9 capacity estimate in
  RFC-001), but worth a sentence in the README so it reads as a considered tradeoff, not a blind
  spot.
- **Hot reload of policies** across N gateway nodes isn't instantaneous — there's a propagation
  window where nodes disagree. Acceptable per NFR4 (bounded inconsistency was already accepted).

## 10. What's Next

Phase 3 scaffolds the repo using the package layout in §3, wires up `docker-compose` for Redis,
and gets a "hello world" reverse proxy running end-to-end before any rate-limit logic is added.
