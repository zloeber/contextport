# ContextPort agents

ContextPort is a local gateway. It turns selected context from one Git working tree into a short-lived capability so a person can bring that context into a chat with an online AI. One Go binary serves a loopback operator dashboard, bearer `/api/v1`, and a read-only guest browser at `/s/{capability}/` for a `read` capability. Skills for that person's agent live in `.agents/skills/use-contextport/` and `.agents/skills/operate-contextport/`. GitHub is not a content source.

Start every session by reading `.pattern/ROUTER.md` before any other work.

## Non-negotiables

- Treat `cmd/`, `internal/`, `web/`, and `tests/` as the source of truth. Docs describe intent; code describes what runs.
- SQLite, local workspace reads, change sets, capabilities, and optional Cloudflare tunnels are implemented. Snapshots are not. There is no GitHub token setting.
- When a feature needs behavior from [gh-relay](https://github.com/soub4i/gh-relay), copy and adapt that source. Do not import `github.com/soub4i/gh-relay` (`internal/` is not a library). See ADR 0003. Do not copy the GitHub client. ADR 0007 is the content source.
- Keep operator routes (`/`, login, health, registration, approval) on the loopback listener. The guest listener serves `/s/{capability}/...`, `/static/`, and bearer `/api/v1`.
- Default scope is `read`. `propose` applies only after loopback approval. `apply` can apply a validated change set without that approval. Filter paths on the server before content is exposed. The remote agent never receives Git credentials or a Git write command.
- Logs are JSON `log/slog` lines and must not include credentials.
- Default bind is `127.0.0.1:8080`. Do not widen it without an explicit config change.
- Run `task check` before calling a change done.

## Commands

| Task | Command |
|------|---------|
| Install toolchains | `mise install && task setup` |
| Run locally | `task dev` |
| Demo handbook | `task dev:demo` |
| Multi-arch binaries | `task build:all` |
| Unit tests | `task test:unit` |
| Integration tests | `task test:integration` |
| Full quality gate | `task check` |
| Image build | `task docker:build` |

## GROW contract

After meaningful work, update this scaffold before ending the session:

- **Router:** current phase, commands, and task routing in `.pattern/ROUTER.md`
- **Context:** facts in the five files under `.pattern/context/`
- **Patterns:** a pattern only when the same problem showed up again, or when a risky path needs a verify checklist
- **Decisions:** new entries with a date and rationale; mark superseded decisions in place
