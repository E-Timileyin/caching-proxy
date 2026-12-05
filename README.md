# Caching Proxy

An HTTP caching reverse proxy in Go. It forwards requests to a single upstream and
caches cacheable `GET` responses in Redis, returning an `X-Cache: HIT|MISS|BYPASS`
header so you can see what happened.

Built on the standard library (`net/http`, `log/slog`) with a hexagonal,
interface-driven design — no web framework.

## Documentation

| Document | Description |
|----------|-------------|
| [ARCHITECTURE.md](ARCHITECTURE.md) | Design, package layout, and rationale |
| [docs/api.md](docs/api.md) | Endpoints and request/response behavior |
| [docs/deployment.md](docs/deployment.md) | Step-by-step VPS deployment guide |
| [docs/performance.md](docs/performance.md) | Performance tuning |
| [docs/ROADMAP.md](docs/ROADMAP.md) | What's implemented vs. still to do |

## Requirements

- **Go 1.25.7+** (see `go.mod`)
- **Redis 6.0+** (running before you start the proxy)

## Quick start

```bash
make install                       # go mod download && tidy
make redis                         # start a local Redis container (redis:7-alpine)

# UPSTREAM_URL is required. It is read from .env when that file exists:
go run ./cmd/proxy --upstream https://api.example.com
# or: cp .env.example .env && add UPSTREAM_URL, then: make run
```

Then:

```bash
curl -i http://localhost:8080/healthz   # 200 "ok"
curl -i http://localhost:8080/          # first call: X-Cache: MISS
curl -i http://localhost:8080/          # again:      X-Cache: HIT
```

Live-reload development: `make dev`.

## Configuration

Set via flags or environment variables — **flags override env**. `UPSTREAM_URL` is
required and validated at startup (must include scheme + host).

| Flag | Env var | Default | Purpose |
|------|---------|---------|---------|
| `--port` | `PORT` | `8080` | HTTP listen port |
| `--upstream` | `UPSTREAM_URL` | — (required) | Target upstream base URL |
| `--ttl` | `CACHE_TTL` | `60` | Cache TTL, seconds |
| `--redis` | `REDIS_ADDR` | `localhost:6379` | Redis address |
| `--redis-db` | `REDIS_DB` | `0` | Redis DB number |
| `--redis-password` | `REDIS_PASSWORD` | — | Redis password |
| `--max-body` | `MAX_BODY_SIZE` | `10` | Max cacheable body size, MB |
| `--timeout` | `UPSTREAM_TIMEOUT` | `10` | Upstream request timeout, seconds |
| `--log-level` | `LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |

> Note: `.env` is loaded by the binary itself (`.env` in the working directory, if it
> exists) before flags are applied. Existing shell variables win over the file, and
> flags win over both. A malformed `.env` fails startup with the offending line —
> fix the file rather than relying on flags to skip it.

## Caching behavior

- **Lookup** happens only for `GET` with no `Authorization` header and no
  auth/session/token cookie — otherwise `X-Cache: BYPASS`.
- **Stored** only when the response is `200 OK`, `≤ MAX_BODY_SIZE`, has no `Set-Cookie`,
  and is not `Cache-Control: no-store`.
- A single flat TTL applies to all entries. `max-age`/`ETag`/`Vary` are not yet honored
  (see [ROADMAP.md](docs/ROADMAP.md)).
- Cache key = SHA-256 of method + normalized (lowercased) URL + sorted query params.

## Common commands

```bash
make test            # unit + integration, race-enabled, writes coverage.html
make test-unit       # ./internal/... only
make lint            # golangci-lint (v2 config in .golangci.yml)
make fmt             # go fmt + gofmt -s
make build           # -> bin/caching-proxy
```

Tests use the in-memory store and `httptest`, so **they don't need Redis running**.

## Project status

The core proxy is fully functional. Remaining work (metrics, `Cache-Control`/`ETag`
support, streaming, more tests, CI, Docker) is tracked in [docs/ROADMAP.md](docs/ROADMAP.md).

## License

See [LICENSE](LICENSE).
