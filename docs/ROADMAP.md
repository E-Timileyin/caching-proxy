# Roadmap — What's Left to Implement

The core proxy is **fully working**: config (flags/env), pass-through forwarding,
Redis-backed caching with `X-Cache: HIT|MISS|BYPASS`, cacheability policy, graceful
shutdown, structured logging, and `/healthz`. This document tracks what is **not yet
done**, derived from the code (stubbed tests, `TODO` markers, and absent features).

Status legend: 🔴 not started · 🟡 partial/stubbed

---

## Tests (highest priority — several are stubs)

- 🟡 **Redis store tests** — `internal/store/redis/store_test.go` is all `t.Skip`
  (Get/Set/Delete, TTL expiry, `ErrNotFound`). Needs `miniredis` or a real Redis.
- 🟡 **Proxy service tests** — `internal/proxy/service_test.go` skips the integration,
  POST-bypass, and upstream-error cases.
- 🟡 **Cache key normalization test** — `internal/cache/key_test.go` `Normalize URL`
  case is incomplete (`t.Skip`).

## Observability

- 🔴 **Metrics** — `internal/observability/metrics.go` is a TODO only. No Prometheus
  registry and no `/metrics` endpoint (cache hit rate, request/upstream latency,
  cache size, counts by status).

## Caching semantics (currently a single flat TTL)

- 🔴 **Honor `Cache-Control`** — only `no-store` is checked; `max-age`, `s-maxage`,
  `private`, `no-cache` are ignored.
- 🔴 **ETag / `If-None-Match`** conditional revalidation (304 handling).
- 🔴 **`Vary` support** — the cache key is method + normalized URL + sorted query only;
  it does not vary on request headers.
- 🔴 **Stale-while-revalidate**.

## Performance

- 🔴 **Streaming for cacheable responses** — a cacheable response within `MAX_BODY_SIZE`
  is fully buffered before the client receives a byte, because the body must exist in
  full to be serialized into Redis. Non-cacheable and oversized responses already
  stream, and every read is capped at `MaxBodySize+1`.
- 🔴 **Request coalescing** (`singleflight`) — concurrent misses for the same key all
  hit the upstream.
- 🔴 **Compression** — store gzip/brotli-compressed bodies.

## Build / Ops

- 🔴 **Real version stamp** — `scripts/build.sh` injects `main.Version/BuildTime/Commit`
  via `-ldflags`, but those vars aren't declared in `cmd/proxy/main.go`, so it's a
  no-op (the banner prints a hardcoded `"dev"`).
- ✅ **Auto-load `.env`** — the binary loads `.env` from the working directory via
  `godotenv` before flags are applied; `air` no longer parses env files.
- 🔴 **CI/CD** — no `.github/workflows/`; add test + lint on PR and a deploy pipeline.
- 🔴 **Committed `Dockerfile` / `docker-compose.yml`** — only a raw `scripts/run-redis.sh`
  exists (a sample Dockerfile lives in `docs/deployment.md`).
- 🔴 **Admin API** — `/admin/cache/clear`, `/admin/stats` (the `Store` already exposes
  `Clear()`).

## Cleanup

- 🔴 **Dead code** — `model.RequestInfo` (`internal/model/request.go`) is defined but
  never used; remove it. (The `server.RootHandler` that earlier versions of this
  document listed does not exist in the code.)

## Stores

- 🔴 **Memory store eviction** — `internal/store/memory` has no LRU/size bound (fine for
  tests, unbounded for real use).
- 🔴 **Alternative stores** — disk-based or multi-tier (memory + Redis).

- 🔴 **Challenge-page caching** — `ShouldStore` only rejects non-`200` responses, so a
  bot challenge served with status `200` (e.g. Cloudflare's `cf-mitigated: challenge`)
  would be stored for the full TTL and served to every client. Not reachable today
  (the challenge returns `403`), so the vendor-specific guard is deliberately deferred
  rather than putting a Cloudflare header into the domain policy — see ADR-0002.

## Security

- 🔴 **Rate limiting** middleware.
- 🔴 **Redis TLS / auth** end-to-end (password is supported via config; TLS is not).
