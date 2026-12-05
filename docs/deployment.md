# VPS Deployment Guide

A step-by-step guide to running `caching-proxy` on a fresh Linux VPS (Ubuntu/Debian
assumed; adjust package commands for other distros). The result: the proxy running
as a hardened `systemd` service behind a live Redis, optionally fronted by Nginx + TLS.

> For architecture and design rationale see [../ARCHITECTURE.md](../ARCHITECTURE.md).
> For what is not yet implemented see [ROADMAP.md](ROADMAP.md).

---

## 1. Prerequisites

- A VPS with root/sudo access (1 vCPU / 1 GB RAM is enough to start).
- **Go 1.25.7+** (matches `go.mod`; do not use the distro's older Go).
- **Redis 6.0+**.
- Open inbound ports for the proxy (e.g. 8080) or for Nginx (80/443).

---

## 2. Provision the server

```bash
sudo apt update && sudo apt upgrade -y
sudo apt install -y git curl ufw
```

### Install Go 1.25.7

The distro package is usually too old. Install from go.dev:

```bash
curl -fsSLO https://go.dev/dl/go1.25.7.linux-amd64.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.25.7.linux-amd64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' | sudo tee /etc/profile.d/go.sh
source /etc/profile.d/go.sh
go version   # go version go1.25.7 linux/amd64
```

### Install Redis

```bash
sudo apt install -y redis-server
sudo systemctl enable --now redis-server
redis-cli ping   # PONG
```

---

## 3. Create a dedicated service user

Run the proxy as an unprivileged user (never root):

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin proxy
sudo mkdir -p /opt/caching-proxy
sudo chown proxy:proxy /opt/caching-proxy
```

---

## 4. Build the binary

```bash
git clone https://github.com/craftbytimi/caching-proxy.git /tmp/caching-proxy
cd /tmp/caching-proxy
make build                       # produces bin/caching-proxy
sudo cp bin/caching-proxy /opt/caching-proxy/
sudo chown proxy:proxy /opt/caching-proxy/caching-proxy
```

> Tip: for zero-toolchain deploys, run `make build` on your workstation and `scp`
> just `bin/caching-proxy` to the VPS — the binary is statically linked.

---

## 5. Configure

The proxy is configured by **flags or environment variables** (flags override env).
`UPSTREAM_URL` is required and must include a scheme + host, or the process exits at
startup. See `.env.example` for the full list of keys.

You can pass config directly in the systemd unit (below), or via an env file. If you
use an env file, create `/etc/caching-proxy.env` (root-owned, `chmod 600`) with the
keys from `.env.example` — this file holds secrets, keep it off version control.

---

## 6. Run as a systemd service

Create `/etc/systemd/system/caching-proxy.service`:

```ini
[Unit]
Description=Caching Proxy
After=network.target redis-server.service
Requires=redis-server.service

[Service]
Type=simple
User=proxy
Group=proxy
WorkingDirectory=/opt/caching-proxy
# Either pass flags here...
ExecStart=/opt/caching-proxy/caching-proxy \
  --port 8080 \
  --upstream https://api.example.com \
  --ttl 300 \
  --redis 127.0.0.1:6379
# ...or load an env file instead of flags:
# EnvironmentFile=/etc/caching-proxy.env
# Note: the binary also loads ./.env from WorkingDirectory when present.
# systemd's environment is real env, so it wins over ./.env.
Restart=always
RestartSec=5

# Hardening
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now caching-proxy
sudo systemctl status caching-proxy
sudo journalctl -u caching-proxy -f     # follow logs (JSON to stdout)
```

Verify it's healthy:

```bash
curl -i http://localhost:8080/healthz    # 200 "ok" (503 if Redis is down)
curl -i http://localhost:8080/           # proxied; look for X-Cache: MISS then HIT
```

---

## 7. Firewall

Expose only what you need. If clients hit the proxy directly:

```bash
sudo ufw allow OpenSSH
sudo ufw allow 8080/tcp
sudo ufw enable
```

If you put Nginx in front (recommended for TLS), allow 80/443 instead of 8080 and
keep the proxy bound to localhost.

---

## 8. (Recommended) Nginx reverse proxy + HTTPS

The proxy speaks plain HTTP. Terminate TLS at Nginx:

```bash
sudo apt install -y nginx certbot python3-certbot-nginx
```

`/etc/nginx/sites-available/caching-proxy`:

```nginx
server {
    listen 80;
    server_name proxy.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

```bash
sudo ln -s /etc/nginx/sites-available/caching-proxy /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
sudo certbot --nginx -d proxy.example.com     # provisions + auto-renews TLS
```

---

## 9. Updating / rolling back

```bash
cd /tmp/caching-proxy && git pull && make build
sudo cp bin/caching-proxy /opt/caching-proxy/caching-proxy
sudo systemctl restart caching-proxy
```

To roll back, keep the previous binary (e.g. `caching-proxy.prev`) and swap it back
before restarting. Cache state lives entirely in Redis, so restarts are safe — the
proxy holds no persistent state and falls back to the upstream on a cache miss.

---

## 10. Harden Redis

Bind Redis to localhost and set an eviction policy so the cache can't exhaust memory.
Edit `/etc/redis/redis.conf`:

```conf
bind 127.0.0.1
maxmemory 512mb
maxmemory-policy allkeys-lru
# Optional: require a password and mirror it into the proxy config (REDIS_PASSWORD).
# requirepass your-strong-password
```

```bash
sudo systemctl restart redis-server
```

Cache data is ephemeral, so persistence (RDB/AOF) is optional — disabling it
(`save ""`) trades durability for speed.

---

## Troubleshooting

| Symptom | Check |
|---------|-------|
| `upstream URL is required` at startup | `--upstream`/`UPSTREAM_URL` not set — nothing auto-loads `.env`; set it in the unit or an `EnvironmentFile`. |
| `could not connect to redis` (exit) | `redis-cli ping`; confirm `--redis` addr and that `redis-server` is up. |
| Port already in use | `sudo lsof -i :8080` |
| Everything returns `X-Cache: BYPASS` | Only `GET` with no `Authorization`/auth cookie is cacheable — see the caching rules in the README. |
| Service logs | `journalctl -u caching-proxy -n 100 --no-pager` |

---

## Docker (alternative)

There is no `Dockerfile`/`docker-compose.yml` in the repo yet (see [ROADMAP.md](ROADMAP.md)).
A minimal image:

```dockerfile
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /caching-proxy ./cmd/proxy

FROM alpine:latest
RUN apk add --no-cache ca-certificates
COPY --from=build /caching-proxy /caching-proxy
EXPOSE 8080
ENTRYPOINT ["/caching-proxy"]
```

```bash
docker build -t caching-proxy .
docker run -p 8080:8080 \
  -e UPSTREAM_URL=https://api.example.com \
  -e REDIS_ADDR=host.docker.internal:6379 \
  caching-proxy
```
