# ContextPort router

> Start every session by reading this file first.

## Project summary

**ContextPort** publishes a read-only view of a repository. Operators register a repo, scan it, and mint a revocable `/s/{capability}/` link. Guests get a file browser. The process is one Go binary with SQLite metadata.

**gh-relay:** path filtering, the GitHub client, and secret scanning in `internal/filter`, `internal/github`, and `internal/secretscan` are adapted from [soub4i/gh-relay](https://github.com/soub4i/gh-relay) (ADR 0003). Do not import that module. Tunnels are still upstream-only.

## Non-negotiables

- Code over docs when they disagree. Planned layering in `docs/architecture/overview.md` is not implemented behavior.
- Operator routes stay separate from the future publication gateway (`/s/{capability}/...`).
- Published repo access is read-only, with server-side path filtering before exposure.
- No MCP or other agent-protocol coupling.
- JSON `log/slog` only. Never log tokens, passcodes, or capability secrets.
- Default listen address is loopback. The container image sets `0.0.0.0:8080` and therefore requires `CONTEXTPORT_OPERATOR_TOKEN`.
- Quality gate is `task check` (gofmt, golangci-lint, race tests, govulncheck).
- Reuse gh-relay source for GitHub reads, allow/deny policy, secret scanning, guest browsing, sessions, and optional tunnels. Leave unused packages upstream.

## Real commands

| Task | Command |
|------|---------|
| Bootstrap | `mise install && task setup` |
| Run | `task dev` (http://127.0.0.1:8080) |
| Demo handbook | `task dev:demo` |
| Build | `task build` → `./bin/contextport` |
| Multi-arch binaries | `task build:all` → `dist/contextport-{linux,darwin}-{amd64,arm64}` |
| Unit tests | `task test:unit` |
| Integration tests | `task test:integration` |
| Lint | `task lint` |
| Format | `task fmt` |
| Full gate | `task check` |
| Image | `task docker:build` |

CI (`.github/workflows/ci.yml`) runs `gofmt -l` (does not rewrite), golangci-lint, `go test -race ./...`, and govulncheck. Pre-commit runs `gofmt -w` and `go test ./...` without `-race`.

## Context map

| Need | Read |
|------|------|
| Components and request flow | `.pattern/context/architecture.md` |
| Language, tools, dependencies | `.pattern/context/stack.md` |
| Naming, tests, logging, errors | `.pattern/context/conventions.md` |
| ADRs, including gh-relay reuse | `.pattern/context/decisions.md` |
| Install, env, quality gate | `.pattern/context/setup.md` |
| Repeated tasks | `.pattern/patterns/INDEX.md` |

Fuller docs live under `docs/`. Prefer those for security intent (`docs/security/`) and the ADR text (`docs/decisions/`).

## GROW contract

After meaningful work, update the scaffold:

- **Router:** phase, commands, and the routing table below
- **Context:** correct the five context files when the repo changed
- **Patterns:** add one only for a repeated or risky path
- **Decisions:** append a dated entry and mark anything it supersedes

## Quick task routing

| You're doing... | Start here |
|-----------------|------------|
| Add an HTTP route or middleware | `.pattern/patterns/add-http-route.md` |
| Add or change `CONTEXTPORT_*` config | `.pattern/patterns/add-config-setting.md` |
| GitHub read, path filter, secret scan, guest browser, session, or tunnel | `.pattern/patterns/reuse-gh-relay.md` |
| Prove a change | `.pattern/patterns/run-quality-gate.md` |
| Understand what exists vs what is planned | `.pattern/context/architecture.md` |
| Decide whether to reuse or invent | `.pattern/context/decisions.md` |

## Current state (2026-12-13)

- Implemented: operator dashboard, guest file browser, hashed capabilities, secret scan gate, demo handbook, SQLite, multi-arch build, GHCR publish and semantic-release on `main`.
- Still ahead: snapshots, analysis, optional tunnels, dashboard auth beyond a single operator token.
- Go 1.26 with `modernc.org/sqlite` so builds stay `CGO_ENABLED=0`.
