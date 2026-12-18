# ContextPort router

> Start every session by reading this file first.

## Project summary

**ContextPort** is a local gateway for one Git working tree. The person who wrote the problem statement wanted select context from that tree brought into chats with providers such as ChatGPT or Claude for a short time. The operator points the process at the directory and mints a revocable capability. A remote agent sends `Authorization: Bearer` on `/api/v1` to read, validate, diff, and apply. The HTML browser at `/s/{token}/` is for a `read` capability and still uses `/api/tree` and `/api/blob`. `/api/commits` is gone. The process is one Go binary with SQLite metadata. There is no GitHub token setting. GitHub Actions, release binaries, and GitHub Pages distribute the binary.

**gh-relay:** path filtering, secret scanning, sessions, and the Cloudflare quick tunnel in `internal/filter`, `internal/secretscan`, `internal/session`, and `internal/tunnel` are adapted from [soub4i/gh-relay](https://github.com/soub4i/gh-relay) (ADR 0003, ADR 0006). Do not import that module. Ngrok stays upstream. The GitHub client is not a content source (ADR 0007).

## Non-negotiables

- Code over docs when they disagree. Planned layering in `docs/architecture/overview.md` is not implemented behavior.
- Operator routes stay on the loopback listener. The guest listener serves `/s/{capability}/...`, `/static/`, and bearer `/api/v1`.
- Default scope is `read`. `propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. Path filtering runs before exposure. The remote agent never receives Git credentials or a Git write command.
- No MCP or other agent-protocol coupling.
- JSON `log/slog` only. Never log tokens, passcodes, or capability secrets.
- Default listen address is loopback. The container image sets `0.0.0.0:8080` and therefore requires `CONTEXTPORT_OPERATOR_TOKEN`.
- Quality gate is `task check` (gofmt, golangci-lint, race tests, govulncheck). `task test:fuzz` is not part of that gate.
- Reuse gh-relay source for allow/deny policy, secret scanning, guest browsing, sessions, and optional tunnels. Leave unused packages upstream. Do not add a GitHub read client.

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
| Fuzz `Clean` for 20s | `task test:fuzz` (`task check` does not run this) |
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
| Path filter, secret scan, guest browser, session, or tunnel | `.pattern/patterns/reuse-gh-relay.md` |
| Local workspace read, change set, or capability scope | `docs/decisions/0007-local-workspace.md` |
| Named endpoint, multi-file proposal, or proposal permissions | `docs/decisions/0008-proposal-gateway.md` |
| Prove a change | `.pattern/patterns/run-quality-gate.md` |
| Understand what exists vs what is planned | `.pattern/context/architecture.md` |
| Decide whether to reuse or invent | `.pattern/context/decisions.md` |
| Implement the Cloudflare tunnel | `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md` |
| Guest reading guide at the copied URL | `docs/superpowers/specs/2026-12-16-guest-guide-design.md` |

## Current state (2026-12-17)

- Implemented: one local Git working tree (ADR 0007), loopback registration, bearer `/api/v1` for read, change sets, sealed proposals, validate, diff, and apply, named endpoints with separate secrets and permissions (ADR 0008), HTML `/s/{token}/` for `read` plus a chat page for `propose` and `apply` whose `/s/{token}/api/v1` URLs carry the token, hashed capabilities (`read` default; `apply` defaults to 1 hour and maxes at 24 hours), secret scan gate, demo handbook as a temporary Git tree, SQLite, multi-arch build, GHCR image and semantic-release binaries on `main`, GitHub Pages (dark theme with a light switch, and Mermaid diagrams rendered in the browser), `install.sh`, optional `quick` and `named` Cloudflare tunnels (ADR 0006). There is no MCP server.
- There is no GitHub content source and no GitHub token setting. The request body limit is 4 MiB. A capability for workspace A cannot read or apply a change set created under workspace B.
- A loopback server without a tunnel is still invisible to ChatGPT and Claude. `cloudflared` must be on `PATH`. The container image does not include it.
- Still ahead: snapshots, analysis, one-time (burn-after-read) guest access, dashboard auth beyond a single operator token.
- Go 1.26 with `modernc.org/sqlite` so builds stay `CGO_ENABLED=0`.
