# Architecture Overview

ContextPort starts as a modular monolith built as one Go binary with SQLite + filesystem storage.

## Current implemented slice

- `cmd/contextport`: process entrypoint.
- `internal/config`: validated runtime configuration.
- `internal/app`: lifecycle + graceful shutdown.
- `internal/server`: HTTP routing, security headers, request limits, health API.
- `web/`: embedded server-rendered templates.

## Target layering

- Dashboard and management API (`/api/v1/...`) for operators.
- Publication gateway endpoints (`/s/{capability}/...`) for external consumers.
- Core services (policy, repository, snapshot, capability, analysis).
- Adapters (GitHub, git, SQLite, filesystem, optional tunnel).

The initial vertical slice intentionally keeps interfaces explicit and small so future phases can add repository publishing behavior incrementally.
