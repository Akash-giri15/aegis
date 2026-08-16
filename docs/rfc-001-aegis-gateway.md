# RFC-001: Aegis — Distributed Rate Limiter & Reverse Proxy Gateway

| | |
|---|---|
| **Status** | Draft v0.1 — under review |
| **Author** | Engineering Team (Principal Eng facilitating) |
| **Reviewers** | TBD — SRE lead, Security, Platform lead |
| **Last updated** | 2026-08-17 |

> Codename "Aegis" is used throughout this doc and future design docs to refer to this system.

---

## 1. Summary

Aegis is a horizontally-scalable, stateless-per-node service that sits directly in the request
path between clients and our backend service pool. It performs two jobs at once: **(a)** enforce
configurable rate-limit policies per client/route, and **(b)** reverse-proxy allowed requests to a
healthy backend using load balancing. This RFC defines the problem, scope, and requirements.
It intentionally does **not** pick an algorithm, storage engine, or language — those are deferred
to the Architecture RFC (Phase 2) so that requirements don't get silently bent to fit a
pre-chosen implementation.

## 2. Problem Statement

Today, rate limiting (where it exists at all) is implemented ad hoc, inside individual services,
with inconsistent semantics: some services return `503`, some silently drop connections, some
have no protection at all. This creates three concrete problems:

1. **No blast-radius containment.** A traffic spike or a buggy retry loop from one client can
   degrade a backend for every other client, because there's no shared enforcement point.
2. **Inconsistent client experience.** API consumers can't build reliable backoff logic because
   throttling behavior differs service to service.
3. **No unified visibility.** We cannot answer "who is driving load right now" or "what would
   happen if we shed 20% of traffic" without per-service archaeology.

We're solving this once, centrally, instead of re-solving it in every service.

## 3. Goals

- Enforce rate limits on a configurable key: IP, API key, authenticated user ID, route, or a
  composite of these.
- Reverse-proxy permitted traffic to a backend pool with health-aware load balancing.
- Add minimal latency overhead (target: single-digit milliseconds at p99 — see §7).
- Scale horizontally with no single point of failure in the gateway tier itself.
- Support dynamic policy updates (no redeploy required to change a limit).
- Give SRE/on-call an operator-controlled "break glass" global throttle for incidents.
- Be observable enough that "why was this request throttled" is answerable from a dashboard,
  not from grepping logs.

## 4. Non-Goals (explicit, with rationale)

| Non-goal | Why we're excluding it |
|---|---|
| Full API gateway features (request/response transformation, protocol translation, GraphQL federation) | Scope creep risk — this is a proxy + limiter, not an API management platform. |
| AuthN/AuthZ | Assume upstream identity is already established (trusted header or JWT already validated) or fall back to IP-based limiting. Revisit in v2 if needed. |
| WAF-style payload inspection (SQLi/XSS filtering) | Different problem domain, different team's mandate. |
| Cross-region / global quota synchronization | Single-region for v1. Global consistency for counters is a hard distributed-systems problem on its own and would delay v1 by quarters for a need we haven't validated yet. |

Non-goals matter as much as goals — they're what keep this project shippable.

## 5. Users & Use Cases

- **Internal platform teams**, who want their downstream service protected from traffic spikes
  without building their own limiter.
- **External API consumers**, who need predictable, documented quota behavior (e.g., tiered
  plans: 100 req/min free tier, 10,000 req/min enterprise tier).
- **SRE / on-call**, who need a fast, low-risk lever to shed load fleet-wide during an incident,
  independent of any single service's deploy cycle.

## 6. Functional Requirements

| ID | Requirement |
|---|---|
| FR1 | Rate-limit requests by a configurable dimension (IP, API key, user ID, route, or composite). |
| FR2 | Support distinct policies per route (e.g., `/search`: 100/min, `/upload`: 10/min). |
| FR3 | Distinguish sustained rate from burst allowance (exact semantics TBD in Architecture phase). |
| FR4 | On rejection, return `429` with a `Retry-After` header and a JSON body (`limit`, `remaining`, `reset`). |
| FR5 | Proxy permitted requests to a healthy backend using a configurable LB strategy. |
| FR6 | Actively and passively health-check backend targets; auto-remove/re-add from rotation. |
| FR7 | Support hot-reload of policies and backend pool membership — no restart required. |
| FR8 | Provide an operator-triggered global/partial throttle for incident response. |
| FR9 | Correctly handle proxy semantics (`X-Forwarded-For`, `Host`, keep-alive) without leaking internal topology to clients. |

## 7. Non-Functional Requirements

| ID | Requirement | Target |
|---|---|---|
| NFR1 | Added latency | p50 ≤ 2ms, p99 ≤ 5ms, p99.9 ≤ 15ms |
| NFR2 | Throughput | 50,000 RPS sustained, 120,000 RPS burst (≤60s) per fleet |
| NFR3 | Availability | 99.99% for the gateway tier — no single node/AZ failure causes user-facing impact |
| NFR4 | Consistency | Bounded over-admission under race conditions is acceptable (target ≤5% overshoot); strict exactness is explicitly *not* required — this is a CAP tradeoff we're making deliberately, to be validated in Phase 2 |
| NFR5 | Scalability | Adding nodes increases capacity ~linearly, no manual resharding |
| NFR6 | Security | TLS termination supported; rate-limit bypass via header spoofing must not be possible (only trust `X-Forwarded-For` from known upstream proxies) |
| NFR7 | Operability | Every throttling decision must be reconstructable from logs/metrics; config changes are audited and revertible |

## 8. High-Level Shape (preview only — detailed in Phase 2)

```
        Clients (external + internal services)
                       │
                L4 LB / Anycast
                       │
   ┌───────────────────▼────────────────────┐
   │        Aegis Gateway Fleet (stateless)   │
   │   [Proxy + RateLimit]  ×N nodes          │
   └───────────────────┬────────────────────┘
                       │
          Shared counter store — TBD:
        Redis? etcd? local + gossip?
                       │
   ┌───────────────────▼────────────────────┐
   │     Backend Service Pool (health-checked) │
   └────────────────────────────────────────┘
```

Minimal admin surface (to be fully spec'd later):
`POST /admin/policies`, `GET /admin/policies`, `POST /admin/backends`, `/healthz`, `/readyz`.

## 9. Capacity Estimation (back-of-envelope)

| Metric | Estimate |
|---|---|
| Steady-state peak RPS | 50,000 |
| Burst RPS (≤60s) | 120,000 |
| Active unique rate-limit keys (1-min window) | ~500,000 |
| Rate-limit checks/sec at peak | ~120,000 |
| Est. memory for local counters (500K keys × ~200B) | ~100 MB/node |
| Target node capacity | ~5,000 RPS/node @ 60% CPU |
| Nodes needed at burst (N+2 headroom) | ~12–14 |

These numbers exist to stress-test the design in Phase 2 — e.g., 120K ops/sec against a
centralized store is very different from 120K ops/sec against local-node counters.

## 10. Alternatives Considered (build vs. buy)

| Option | Pros | Cons |
|---|---|---|
| Envoy + external rate-limit service (e.g., Lyft's `ratelimit`) | Battle-tested, less code to own | Extra gRPC hop adds latency; less control over custom policy logic |
| Nginx + `lua-resty-limit-traffic` | Mature, fast | Harder to unit test/observe with our Go tooling; clunky dynamic config |
| Cloud LB rate-limiting (e.g., AWS WAF rate rules) | Fully managed | Limited algorithm flexibility, vendor lock-in, doesn't solve our custom LB-to-backend needs |
| **Custom-built service (proposed direction)** | Full control, single hop for proxy+limit, fits team's operational expertise | We own 100% of the maintenance burden |

Leaning toward a custom build, but this is exactly the kind of call that should be argued over
in review, not asserted unilaterally — flagging it as **open for debate**.

## 11. Success Metrics (SLIs → will become SLOs)

- Gateway-added latency (p50/p99/p99.9)
- Proxy success rate (excluding legitimate 429s/backend 5xxs)
- Rate-limit accuracy: measured overshoot % vs. configured limit under load test
- Gateway tier availability

## 12. Risks

- **Hot key problem** — one very high-traffic client could overwhelm a single counter/shard.
- **Store bottleneck/SPOF** if we centralize counting naively.
- **Clock skew** across nodes affecting any window-based algorithm.
- **Config propagation lag** causing inconsistent enforcement mid-rollout.
- **Thundering herd** on cache or config reload after a restart.

## 13. Rollout Strategy (brief — expanded in Phase 7)

1. **Shadow mode**: compute and log throttling decisions without enforcing them, validate
   against real traffic.
2. **Canary**: enforce on a small % of traffic / a low-risk route.
3. **Full rollout** with a per-route kill switch for instant rollback.

## 14. Open Questions — Handed to Phase 2 (Architecture & Algorithm Selection)

1. Centralized (Redis/etcd) vs. decentralized (local + gossip) counting — which
   latency/consistency tradeoff do we accept?
2. Algorithm: token bucket, sliding window counter, or GCRA?
3. Runtime/language — Go is the team's default lean; do we ratify that or evaluate alternatives?
4. TLS termination at this layer, or pass-through?
5. How do we avoid painting ourselves into a corner if multi-region becomes a requirement later?

---
*This is a living document. Once reviewed, §14 becomes the agenda for RFC-002 (Architecture).*
