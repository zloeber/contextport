---
title: Conventions
updated: 2026-12-17
---

# Conventions

## Layout

| Path | Role |
|------|------|
| `cmd/contextport` | `main` only: load config, logger, signals |
| `internal/config` | defaults, env, `Validate`. No GitHub token |
| `internal/app` | server lifecycle, workspace registration, both listeners |
| `internal/server` | operator mux, guest mux, bearer `/api/v1` |
| `internal/policy` | path clean, mandatory deny, gitignore |
| `internal/workspace` | local Git working tree reads and `rev-parse` / `status` |
| `internal/changeset` | stage, validate, diff, apply |
| `internal/proposal` | transport-independent sealed proposals |
| `internal/filter`, `internal/secretscan`, `internal/session`, `internal/tunnel` | adapted gh-relay behavior. No `internal/github` |
| `web` | `//go:embed` templates and static files |
| `tests/integration` | HTTP tests through `httptest.NewServer` |
| `internal/store` | SQLite. Embedded SQL runs when the database opens |
| `docs/decisions` | ADRs. Pattern decisions summarize them; they do not replace them |

Packages stay small. gh-relay copies land in a matching `internal/` package (`filter`, `secretscan`, `session`, `tunnel`) instead of being folded into `server`. Content reads go through `internal/workspace`, not a GitHub client.

## Naming

- Env vars are `CONTEXTPORT_` plus screaming snake case. Document the default in `docs/development/setup.md` and `.pattern/context/setup.md`.
- JSON fields on API structs use explicit `json` tags (`internal/server` `statusResponse`).
- Handler helpers are unexported (`withAccessLog`, `withSecurityHeaders`).
- Tests are `TestXxx` beside the code, or `tests/integration` when they dial an `httptest` server.

## Errors and logging

- Startup config errors use the default `slog` logger and `os.Exit(1)` before the app logger exists.
- Runtime failures log with `"error", err` and exit 1.
- Wrap server failures with `fmt.Errorf("...: %w", err)`.
- Validation errors are `fmt.Errorf` strings, not sentinel vars.
- `getEnv` uses `os.LookupEnv`, so an empty exported value replaces the default.
- Access logs are Info. Panics are Error via `withRecover`. Do not log Authorization headers, tokens, or request bodies.
- Ignored write errors in handlers use `_ =` (errcheck is enabled).

## HTTP

- Register routes on the mux inside `NewHandler`. Middleware wraps the mux once.
- `GET /` is exact-match. Other paths under `/` must be registered themselves or they 404.
- Security headers apply to every response, including health and 404.
- Template render failure returns 500 with `template render failed`.

## Tests

- Table-free `t.Fatalf` assertions, as in `internal/server/server_test.go` and `internal/config/config_test.go`.
- Config tests set env with `t.Setenv`.
- Race detector is on for `task test` and CI. Pre-commit omits `-race`.
- `task test:unit` is `go test -race ./cmd/... ./internal/... ./web/...`.
- `task test:integration` is `go test -race ./tests/integration/...`.
- `task test:fuzz` is `go test ./internal/policy/ -fuzz=FuzzClean -fuzztime=20s`. `task check` does not run it. `go test` still runs the `FuzzClean` seed corpus.

## Formatting

`gofmt` on `./cmd ./internal ./tests ./web`. CI fails if `gofmt -l` prints anything. `task fmt` rewrites those trees.
