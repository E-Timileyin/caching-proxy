# Architecture

A single-upstream HTTP caching reverse proxy: one Go process, Redis for storage, no
web framework. This document describes **what the system is now**, not what it was
planned to become. The original 12-phase development plan that preceded it is in git
history (`7543f1b`); work still outstanding lives in [docs/ROADMAP.md](docs/ROADMAP.md).

- [README.md](README.md) — quick start, configuration reference
- [docs/ROADMAP.md](docs/ROADMAP.md) — implemented vs. not yet started
- [docs/api.md](docs/api.md) — endpoint and header contract
- [docs/deployment.md](docs/deployment.md) — VPS runbook
- [docs/performance.md](docs/performance.md) — measurement and tuning
- Decisions: `~/.pi/agent/decisions/` (`0002-outbound-request-identity.md`)

---

## 1. Constraints that shaped the design

These are the reasons the system looks the way it does. Change one and re-read the
whole document.

| Constraint | Consequence |
|---|---|
| Exactly one upstream, fixed at startup | No routing layer, no upstream registry, no load balancing |
| Caching is `GET`-only with a flat TTL | No `max-age`/`ETag`/`Vary` machinery yet; one TTL for every entry |
| Correctness beats hit rate | Anything credential-bearing or session-scoped is `BYPASS`, never stored |
| Single process, no cluster coordination | No distributed locks, no request coalescing, no cross-instance cache coherence |
| Redis is the production store | The binary refuses to start without it; there is no disk tier |
| Standard library only for HTTP | `net/http` + `log/slog`, no framework, no router |

---

## 2. Style: hexagonal, and where the seam actually is

Ports-and-adapters on the standard `cmd/` + `internal/` layout. The domain
(`internal/proxy`) depends only on interfaces; concrete adapters are injected at the
single composition root.

```
                    cmd/proxy/main.go          ← composition root
                            │
        ┌───────────────────┼───────────────────┐
        ▼                   ▼                   ▼
   internal/store      internal/cache     internal/upstream
     (PORT)              (PORT)              (PORT)
        │                   │                   │
   ┌────┴────┐          ┌───┴───┐            HTTPClient
   ▼         ▼          ▼       ▼
 redis     memory   SimplePolicy SimpleKeyGenerator
(prod)    (tests)
```

`internal/proxy` never imports `go-redis`, never opens a socket, and never builds a
cache key itself. That is the property worth protecting — everything else in this
document is negotiable.

**Dependency rule, as enforced today:**

| Package | May import | Must not import |
|---|---|---|
| `internal/proxy` | `store`, `cache`, `upstream`, `model`, stdlib | `go-redis`, `config` |
| `internal/store` | `model` | `cache`, `proxy`, `config` |
| `internal/store/redis` | `store`, `model`, `go-redis` | `proxy`, `config` |
| `internal/cache` | stdlib | `store`, `upstream`, `proxy` |
| `internal/upstream` | stdlib | `store`, `cache`, `proxy` |
| `internal/config` | stdlib, `godotenv` | any adapter |
| `cmd/proxy` | everything | — |

**One deliberate deviation:** interfaces live in the port package (`store.Store`,
`cache.Policy`, `upstream.Client`), not in the consumer (`internal/proxy`). Putting
them next to the consumer would be marginally more idiomatic Go; keeping them next to
their implementations keeps the package boundaries self-describing, and with a single
consumer there is nothing to decouple from yet. Revisit when a second consumer appears.

---

## 3. Packages

| Package | Role | Owns |
|---|---|---|
| `cmd/proxy` | Composition root | Wiring, startup ordering, signal handling, process lifetime |
| `internal/config` | Input | Env + flag parsing, `.env` loading, validation, defaults |
| `internal/proxy` | Domain | The cache decision: policy → key → lookup → forward → store → respond |
| `internal/cache` | Policy port | Cacheability rules, key derivation, the buffering cap |
| `internal/store` | Storage port | The `Store` interface and `ErrNotFound` |
| `internal/store/redis` | Adapter | Redis connection and JSON serialization |
| `internal/store/memory` | Adapter | Test store: map + RWMutex + expiry, no eviction |
| `internal/upstream` | Upstream port | Outbound request construction, hop-by-hop header hygiene, connection pooling |
| `internal/server` | Transport | `http.Server` lifecycle, middleware chain, `/healthz` |
| `internal/observability` | Cross-cutting | `slog` logger, request IDs, startup banner |
| `internal/model` | Shared types | `CachedResponse`, `CacheStatus` |
| `test/integration` | Verification | End-to-end MISS→HIT through real HTTP |

---

## 4. Ports

```go
type Store interface {
    Get(ctx, key) (*model.CachedResponse, error)   // store.ErrNotFound when absent
    Set(ctx, key, *model.CachedResponse, ttl) error
    Delete(ctx, key) error
    Clear(ctx) error
    Ping(ctx) error
    Close() error
}

type Policy interface {
    ShouldCache(req *http.Request) bool
    ShouldStore(req *http.Request, resp *http.Response) bool
    MaxBodySize() int64                            // hard buffering cap, bytes
}

type KeyGenerator interface {
    Generate(method, urlStr string, headers map[string][]string) string
}

type Client interface {
    Forward(ctx, *http.Request) (*http.Response, error)
    Close() error
}
```

`Policy.MaxBodySize()` exists so the buffering cap stays a policy concern instead of
leaking config into the service — the service asks the policy, it does not know about
`config`.

`KeyGenerator.Generate` accepts `headers` and ignores them. That parameter is the
reserved seam for `Vary`; until it is used, the cache key has **no header input**.

---

## 5. Request flows

**Cacheable `GET`, cold:**

```
middleware: Recovery → RequestID → Logging
  → mux: /healthz? no
  → proxy.Service.ServeHTTP
      policy.ShouldCache        GET + no Authorization + no session/auth/token cookie
      keyGen.Generate           sha256(method + normalized URL + sorted query)
      store.Get                 ──► HIT: headers, X-Cache: HIT, cached body
                                └─► miss
      upstream.Forward          client request cloned, hop-by-hop stripped, path joined
      policy.ShouldStore        status 200 + size ≤ cap + no Set-Cookie + no no-store
      io.ReadAll(LimitReader)   ≤ MaxBodySize+1 bytes; oversized streams the remainder
      store.Set                 JSON under key, flat TTL
      writeResponse             upstream headers, then X-Cache stamped last
```

**Not cacheable** (`POST`, `Authorization`, session-ish cookie): forward with
`X-Cache: BYPASS`. The response is never read into memory and never stored.

**Already too large** (`Content-Length` > cap): `ShouldStore` rejects before the body
is touched, so the response streams straight through.

---

## 6. Invariants

Regress any of these and it is a bug, not a preference.

1. **Only `main` constructs adapters.** Nothing below the composition root wires its
   own dependencies.
2. **Credential-bearing traffic is never stored.** `Authorization` header or a
   cookie whose name contains `session`/`auth`/`token` ⇒ `BYPASS`.
3. **Never store what the origin marked private.** `Set-Cookie` or
   `Cache-Control: no-store` ⇒ not stored.
4. **The cache key has no header input.** Consequence: `Vary` is not honored.
5. **No response is buffered past `MaxBodySize+1` bytes.** Uncached and oversized
   responses stream.
6. **`X-Cache` is stamped after copying upstream headers**, so the origin cannot
   shadow it.
7. **Startup fails fast.** Invalid config or unreachable Redis ⇒ the process exits.
   A proxy that cannot cache is not a proxy that should serve.

---

## 7. Failure and operability

| Failure | Behaviour | Blast radius |
|---|---|---|
| Config invalid (`upstream` missing/malformed) | `log.Fatal` at startup | None — process never listens |
| Redis unreachable at boot | `log.Fatal` | None — process never listens |
| Redis `Get` error at runtime | Logged, treated as a miss, request forwarded | Full upstream load; no cache benefit |
| Redis `Set` error at runtime | Logged, response still served | No cache benefit, no user-visible error |
| Upstream unreachable / timeout | `502 Bad Gateway` | That request only |
| Upstream returns 4xx/5xx | Passed through verbatim, `X-Cache: MISS`, not stored | Origin's problem, surfaced honestly |
| Panic in a handler | `Recovery` middleware → `500`, logged with `request_id` | That request only |
| `/healthz` when Redis is down | `503` with the store error | Load balancer can drain the instance |

**What breaks first: Redis.** A runtime Redis outage degrades the process into a slow
pass-through proxy — every request misses and hits the origin. That is the intended
degradation (fail-open on cache reads), but it means Redis availability is directly
upstream availability. There is no circuit breaker and no negative caching.

**Observability today:** structured JSON on stdout (`slog`), `X-Request-ID` on every
response and echoed in logs, `X-Cache` as the cache verdict, request duration in ms.
There are **no metrics** — `internal/observability/metrics.go` is a comment. Hit rate
and upstream latency are not measurable in production yet; see ROADMAP.

**Not covered by any limit:** incoming request bodies. `MAX_BODY_SIZE` applies to
responses only; non-`GET` request bodies stream to the origin unbounded.

---

## 8. Where a new feature goes

| Feature | Home | Note |
|---|---|---|
| New storage backend | `internal/store/<x>` implementing `Store`, wired in `main` | Memory adapter shows the minimum surface |
| `Cache-Control: max-age`, `ETag`, `304` | `cache.Policy` + `CachedResponse.CachedAt` | TTL is currently flat and config-supplied |
| `Vary` support | `KeyGenerator.Generate`'s unused `headers` param | Changes every stored key — cache miss storm on deploy |
| Origin credentials / service tokens | `upstream` adapter, from `config` | See ADR-0002; never sourced from the client request |
| Metrics / `/metrics` | `internal/observability` + a `server` handler | Cache hit rate, upstream latency, store latency |
| Admin API (`/admin/cache/*`) | `server` handlers over `Store.Clear`/`Ping` | `Clear` already exists on the port |
| Request coalescing | Between `store.Get` and `upstream.Forward` in `proxy.Service` | Needs a keyed singleflight; single process only |

---

## 9. Deliberate non-goals

Stated so they stop resurfacing as gaps: multiple upstreams, TLS termination,
WebSocket passthrough, request/response body transformation, cross-instance cache
coherence, and Bot-challenge solving. The first four are a different product; the
last is hostile to the origin operator and is not implemented by design.

A consequence worth naming: **this proxy cannot sit in front of an origin that
requires a bot challenge.** A challenge is origin-bound — the interstitial's
verification script cannot complete under a different hostname, and the clearance
cookie never exists for the proxy's origin. The proxy is an origin client, not a
browser. Point it at a challenge-free origin, or authenticate to the origin at the
`upstream` boundary (ADR-0002).
