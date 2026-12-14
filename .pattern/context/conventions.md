---
title: Conventions
updated: 2026-12-13
---

# Conventions

## Layout

| Path | Role |
|------|------|
| `cmd/contextport` | `main` only: load config, logger, signals |
| `internal/config` | defaults, env, `Validate` |
| `internal/app` | server lifecycle |
| `internal/server` | mux, middleware, handlers |
| `web` | `//go:embed` templates and static files |
| `tests/integration` | HTTP tests through `httptest.NewServer` |
| `migrations` | SQL files. None are applied yet |
| `docs/decisions` | ADRs. Pattern decisions summarize them; they do not replace them |

Packages stay small. Do not add a new `internal/` package until a type needs a boundary the existing four do not provide. gh-relay copies should land in a matching `internal/` package (`filter`, `github`, `secretscan`, `session`, `tunnel`) instead of being folded into `server`.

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

## Formatting

`gofmt` on `./cmd ./internal ./tests ./web`. CI fails if `gofmt -l` prints anything. `task fmt` rewrites those trees.
