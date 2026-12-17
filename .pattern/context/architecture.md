---
title: Architecture
updated: 2026-12-16
---

# Architecture

ContextPort is one Go process. A person uses it to publish selected context from a private git repository as a URL that stays valid for 1 hour, 8 hours, 24 hours, or 7 days. An online AI that can issue HTTPS GET requests reads `/s/{capability}/api/tree` and `/api/blob`. The GitHub token never leaves this process. The guest link is reusable until expiry or revocation. It is not one-time.

It serves an operator dashboard and a guest browser, and it stores publications in SQLite.

## Process

`cmd/contextport` loads config, builds a JSON `slog` logger, and runs `internal/app` until SIGINT/SIGTERM. `version` is `"dev"` unless `-ldflags -X main.version=` overrides it. The image build passes the git SHA.

`internal/app` opens SQLite, chooses the GitHub client or the demo handbook, and shuts the server down with `Server.ShutdownTimeout` (default 10s). When `CONTEXTPORT_TUNNEL` is `quick` or `named`, it also binds `CONTEXTPORT_TUNNEL_LISTEN` for guest traffic and starts `cloudflared`. A tunnel failure leaves the main server up. Shutdown stops `cloudflared`, then both listeners.

## Request path

Outer middleware runs first: access log (capability paths redacted), security headers, max body, recover, then the mux.

| Path | Who |
|------|-----|
| `GET /` | Operator dashboard |
| `POST /repos`, `/publications`, scan, delete, revoke | Operator mutations, CSRF required |
| `GET /s/{token}/` | Guest reading guide |
| `GET /s/{token}/browse` | Guest file browser |
| `GET /s/{token}/api/tree`, `/blob`, `/commits` | Guest JSON, GET only |
| `GET /healthz`, `/readyz`, `/api/v1/health` | Process health. Readiness pings SQLite |
| `GET /static/` | Embedded CSS, JS, and icon |
| `POST /tunnel/start`, `POST /tunnel/stop` | Operator, only when the tunnel mode is `quick` or `named` |
| Guest listener `GET /s/...`, `GET /static/` | Public tunnel. No dashboard, health, or operator routes |

`/readyz` is 503 until the database answers. Guest POSTs are 405.

## Boundaries

Operator pages and guest pages do not share a template. Guest file reads go through the publication policy: deny wins, and a blob is served only when its path is on the filtered tree. The raw capability is not stored.

Snapshots are not implemented. `quick` and `named` Cloudflare tunnels are implemented (ADR 0006). Ngrok is not.

## gh-relay

`internal/filter`, `internal/github`, `internal/secretscan`, and the Cloudflare quick-tunnel launcher in `internal/tunnel` are the adapted packages. Publications outlive the process. Do not replace that with `gh-relay share`.
