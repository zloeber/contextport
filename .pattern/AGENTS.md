# ContextPort agents

ContextPort is a self-hosted gateway. It turns selected context from a private git repository into a short-lived URL so a person can bring that context into a chat with an online AI. One Go binary serves an operator dashboard and a read-only guest browser at `/s/{capability}/`. Skills for that person's agent live in `.agents/skills/use-contextport/` and `.agents/skills/operate-contextport/`.

Start every session by reading `.pattern/ROUTER.md` before any other work.

## Non-negotiables

- Treat `cmd/`, `internal/`, `web/`, and `tests/` as the source of truth. Docs describe intent; code describes what runs.
- SQLite, capabilities, and GitHub reads are implemented. Snapshots and tunnels are not.
- When a feature needs behavior from [gh-relay](https://github.com/soub4i/gh-relay), copy and adapt that source. Do not import `github.com/soub4i/gh-relay` (`internal/` is not a library). See ADR 0003.
- Keep the operator surface (`/`, `/api/v1/...`) separate from the future external publication surface (`/s/{capability}/...`).
- Published repository access stays read-only. Filter paths on the server before content is exposed.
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
