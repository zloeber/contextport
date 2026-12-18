---
title: Architecture
updated: 2026-12-17
---

# Architecture

ContextPort is one Go process. It points at one local Git working tree and mints a capability an online AI can use for a short time. The default scope is `read`. `read` and `propose` last 1 hour, 8 hours, 24 hours, or 7 days. `apply` defaults to 1 hour and maxes at 24 hours. The secret is shown once, stored as SHA-256, and keeps working until expiry or revocation. It is not one-time.

GitHub is not a content source. There is no GitHub token setting. GitHub Actions, release binaries, and GitHub Pages distribute the binary.

Agents that can set a header send `Authorization: Bearer` on `/api/v1` for read, change sets, proposals, validate, diff, and apply. A chat that can only open links uses `/s/{token}/`. `read` still browses `/s/{token}/api/tree` and `/api/blob`. `propose` and `apply` open a page that lists `/s/{token}/api/v1` URLs, with the token in the path and no Authorization header. `/browse` stays `read` only. `/api/commits` is gone.

`POST /api/v1/proposals` stores one sealed multi-file proposal and does not write the work tree. `GET` on that collection is read-only. `POST .../apply` is the write. An endpoint is a named capability. Its path prefixes narrow the workspace policy and cannot lift a hard deny.

`propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. The remote agent never receives Git credentials or a Git write command. Git metadata is `rev-parse` and `status` with a cleared environment.

The request body limit is 4 MiB (`CONTEXTPORT_MAX_REQUEST_BYTES` / `MaxRequestBytes`).

## Process

`cmd/contextport` loads config, builds a JSON `slog` logger, and runs `internal/app` until SIGINT/SIGTERM. `version` is `"dev"` unless `-ldflags -X main.version=` overrides it. The image build passes the git SHA.

`internal/app` opens SQLite, registers `CONTEXTPORT_WORKSPACE` or the demo handbook tree, and shuts the server down with `Server.ShutdownTimeout` (default 10s). When `CONTEXTPORT_TUNNEL` is `quick` or `named`, it also binds `CONTEXTPORT_TUNNEL_LISTEN` for guest traffic and starts `cloudflared`. A tunnel failure leaves the main server up. Shutdown stops `cloudflared`, then both listeners.

## Request path

Outer middleware runs first: access log (capability paths redacted), security headers, max body, recover, then the mux.

| Path | Who |
|------|-----|
| `GET /`, `GET /login` | Operator dashboard and login, loopback listener |
| `POST /workspaces`, `/publications`, scan, delete, revoke | Operator mutations, CSRF required |
| `POST /changesets/{id}/approve` | Loopback operator approval. Absent from the guest mux |
| `POST /changesets/{id}/discard` | Loopback discard of a change set or proposal. Does not write the work tree |
| `POST /endpoints`, `/endpoints/{id}/rotate`, `/endpoints/{id}/permissions` | Loopback endpoint create, rotation, and permission changes |
| `GET /s/{token}/`, `GET /s/{token}/browse` | HTML guide and file browser. `read` only |
| `GET /s/{token}/api/tree`, `/api/blob` | HTML browser JSON. `/api/commits` is not registered |
| `GET /api/v1/workspace`, `/tree`, `/blob`, `/search`, `/status` | Bearer capability. `read`, `propose`, and `apply` |
| `POST /api/v1/changesets`, file, validate, diff, apply, delete | Bearer `propose` or `apply`. A foreign workspace's change set is 404. Another endpoint's change set is 404 |
| `POST /api/v1/proposals` | Bearer `propose` or `apply`. Stores a sealed proposal. Does not apply it |
| `GET /api/v1/proposals`, `/proposals/{id}`, `/proposals/{id}/status` | Bearer `inspect_proposals`. Read-only. `inspect_all` sees every proposal in the workspace |
| `POST /api/v1/proposals/{id}/validate` | Rechecks hashes and policy. Does not change stored bytes |
| `POST /api/v1/proposals/{id}/apply` | Writes only when the endpoint may apply and the base hashes still match |
| `GET /healthz`, `/readyz`, `/api/v1/health` | Operator listener. Readiness pings SQLite |
| `GET /static/` | Embedded CSS, JS, and icon |
| `POST /tunnel/start`, `POST /tunnel/stop` | Operator, only when the tunnel mode is `quick` or `named` |
| Guest listener | `/s/...`, `/static/`, and bearer `/api/v1`. No dashboard, login, health, registration, or approval |

`/readyz` is 503 until the database answers. Guest POSTs to `/s/{token}/` are 405.

## Boundaries

Operator pages and guest pages do not share a template. Every read and write uses the same path policy. The raw capability is not stored. A capability cannot read or apply a change set created under another workspace.

Snapshots are not implemented. `quick` and `named` Cloudflare tunnels are implemented (ADR 0006). Ngrok is not. The local workspace gateway is ADR 0007.

## gh-relay

`internal/filter`, `internal/secretscan`, `internal/session`, and the Cloudflare quick-tunnel launcher in `internal/tunnel` are the adapted packages. `internal/github` is not in this tree. Do not replace publications with `gh-relay share`.

`internal/policy`, `internal/workspace`, and `internal/changeset` are local. Content hashes are SHA-256 of file bytes. Apply uses a temp file and `rename`, then restores backups if a later file fails.
