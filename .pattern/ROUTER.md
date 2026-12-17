# ContextPort router

> Start every session by reading this file first.

## Project summary

**ContextPort** publishes selected context from a private git repository as a short-lived URL an online AI can read. The person who wrote the problem statement wanted select remote context of complex private git projects brought into chats with providers such as ChatGPT or Claude via a simple URL for a short period of time. Operators register a repo, scan it, and mint a revocable `/s/{capability}/` link. Guests, including those AI chats, get a file browser and `GET /api/tree`, `/api/blob`, and `/api/commits`. The process is one Go binary with SQLite metadata. The GitHub token stays on the server.

**gh-relay:** path filtering, the GitHub client, secret scanning, and the Cloudflare quick tunnel in `internal/filter`, `internal/github`, `internal/secretscan`, and `internal/tunnel` are adapted from [soub4i/gh-relay](https://github.com/soub4i/gh-relay) (ADR 0003, ADR 0006). Do not import that module. Ngrok stays upstream.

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
| Install a release | `sh install.sh` |

CI (`.github/workflows/ci.yml`) runs `gofmt -l` (does not rewrite), golangci-lint, `go test -race ./...`, govulncheck, and `sh tests/scripts/install_detect_test.sh`. On a push to `main` that cuts a semantic-release version, and on a `v*` tag, the release-assets job publishes `contextport-{linux,darwin}-{amd64,arm64}` plus `SHA256SUMS`. `.github/workflows/pages.yml` builds the README site on every pull request and deploys it to GitHub Pages on `main` when Pages is enabled. Pre-commit runs `gofmt -w` and `go test ./...` without `-race`.

Agent skills for a user's chat, not for editing this repo: `.agents/skills/use-contextport/SKILL.md` (read a guest URL) and `.agents/skills/operate-contextport/SKILL.md` (install and run).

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
| Implement the Cloudflare tunnel | `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md` |
| Guest reading guide at the copied URL | `docs/superpowers/specs/2026-12-16-guest-guide-design.md` |

## Current state (2026-12-14)

- Implemented: operator dashboard, guest file browser and JSON API, hashed capabilities with a 1h/8h/24h/7d TTL and revocation, secret scan gate, demo handbook, SQLite, multi-arch build, GHCR image and semantic-release binaries on `main`, GitHub Pages, `install.sh`, optional `quick` and `named` Cloudflare tunnels (ADR 0006).
- A loopback server without a tunnel is still invisible to ChatGPT and Claude. `cloudflared` must be on `PATH`. The container image does not include it.
- Still ahead: snapshots, analysis, one-time (burn-after-read) guest access, dashboard auth beyond a single operator token. Local folder sources are a separate effort.
- Go 1.26 with `modernc.org/sqlite` so builds stay `CGO_ENABLED=0`.
