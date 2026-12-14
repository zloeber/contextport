---
title: Architecture
updated: 2026-12-14
---

# Architecture

ContextPort is one Go process. A person uses it to publish selected context from a private git repository as a URL that stays valid for 1 hour, 8 hours, 24 hours, or 7 days. An online AI that can issue HTTPS GET requests reads `/s/{capability}/api/tree` and `/api/blob`. The GitHub token never leaves this process. The guest link is reusable until expiry or revocation. It is not one-time.

It serves an operator dashboard and a guest browser, and it stores publications in SQLite.

## Process

`cmd/contextport` loads config, builds a JSON `slog` logger, and runs `internal/app` until SIGINT/SIGTERM. `version` is `"dev"` unless `-ldflags -X main.version=` overrides it. The image build passes the git SHA.

`internal/app` opens SQLite, chooses the GitHub client or the demo handbook, and shuts the server down with `Server.ShutdownTimeout` (default 10s).

## Request path

Outer middleware runs first: access log (capability paths redacted), security headers, max body, recover, then the mux.

| Path | Who |
|------|-----|
| `GET /` | Operator dashboard |
| `POST /repos`, `/publications`, scan, delete, revoke | Operator mutations, CSRF required |
| `GET /s/{token}/` | Guest file browser |
| `GET /s/{token}/api/tree`, `/blob`, `/commits` | Guest JSON, GET only |
| `GET /healthz`, `/readyz`, `/api/v1/health` | Process health. Readiness pings SQLite |
| `GET /static/` | Embedded CSS, JS, and icon |

`/readyz` is 503 until the database answers. Guest POSTs are 405.

## Boundaries

Operator pages and guest pages do not share a template. Guest file reads go through the publication policy: deny wins, and a blob is served only when its path is on the filtered tree. The raw capability is not stored.

Snapshots and tunnels are not implemented. Local folder sources are specified in ADR 0005 and are not implemented. Resume that work only after Cloudflare tunnel integration is on `main`.

## gh-relay

`internal/filter`, `internal/github`, and `internal/secretscan` are the adapted packages. Publications outlive the process. Do not replace that with `gh-relay share`.
