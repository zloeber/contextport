# ContextPort

Publish knowledge, not infrastructure.

ContextPort is a self-hosted knowledge publishing and access gateway for private repositories. It provides:

- A browser-first operator dashboard.
- A separate external HTTP interface for published content.
- Security-first publication controls and capability-based access (planned in phased delivery).

## Current status (Phase 0 foundation)

This repository now includes:

- A modular monolith Go codebase scaffold.
- Environment-driven configuration with validation.
- Structured logging (`log/slog`).
- Initial HTTP server with health endpoints:
  - `GET /healthz`
  - `GET /readyz`
  - `GET /api/v1/health`
- Initial server-rendered dashboard shell at `GET /`.
- Reproducible tooling with mise + Taskfile.
- Unit and integration test foundations.
- CI workflow for format/lint/test/vulnerability checks.

## Quickstart

```bash
mise install
task setup
task dev
```

Then open: <http://127.0.0.1:8080>

## Development tasks

Run a full local quality gate:

```bash
task check
```

See `docs/development/setup.md` and `docs/development/tasks.md` for details.
