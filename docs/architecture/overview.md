# Architecture Overview

ContextPort starts as a modular monolith built as one Go binary with SQLite + filesystem storage.

## Current implemented slice

- `cmd/contextport`: process entrypoint.
- `internal/config`: validated runtime configuration.
- `internal/app`: lifecycle, SQLite open, graceful shutdown.
- `internal/store`: repositories, hashed capabilities, access events.
- `internal/github`: GitHub read client and the built-in demo handbook.
- `internal/filter` and `internal/secretscan`: adapted from gh-relay.
- `internal/publish`: scan-then-publish and guest file reads.
- `internal/server`: operator dashboard, guest API, health endpoints, guest-only tunnel listener.
- `internal/tunnel`: optional `cloudflared` quick and named tunnels.
- `web/`: operator dashboard and guest file browser.

## Target layering

- Dashboard and management API (`/api/v1/...`) for operators.
- Publication gateway endpoints (`/s/{capability}/...`) for external consumers.
- Core services (policy, repository, snapshot, capability, analysis).
- Adapters (GitHub, git, SQLite, filesystem, optional tunnel).

GitHub reads, path filtering, secret scanning, and the Cloudflare quick tunnel are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See ADR 0003 and ADR 0006. Snapshots and analysis are still ahead.
