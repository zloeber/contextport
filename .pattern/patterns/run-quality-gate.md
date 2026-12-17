---
name: run-quality-gate
tags: [ci, test]
---

# Run the quality gate

## Context

`task check` is the local match for `.github/workflows/ci.yml`, except CI refuses unformatted files instead of rewriting them.

## Steps

1. `mise install` once per machine so `task` and `golangci-lint` exist.
2. `task setup` once per clone so `govulncheck` is installed.
3. `task check`.

Order inside `task check`: `gofmt -w` on `cmd`, `internal`, `tests`, and `web`; `golangci-lint run ./...`; `task test` (unit then integration, both `-race`); `govulncheck ./...`.

## Gotchas

- CI's format step is `gofmt -l` and exits 1 if it prints paths. A local `task check` rewrites files, so a green local run can still leave an uncommitted format diff that CI would have failed on before the rewrite.
- Pre-commit runs `go test ./...` without `-race`. A race can pass the hook and fail CI.
- `task test:unit` does not include `./tests/integration/...`. CI's `go test -race ./...` does.
- golangci-lint enables errcheck. New `Write`, `Close`, and `Encode` calls need an explicit error check or `_ =`.
- `govulncheck` is not in `.mise.toml`. `task check` fails with "command not found" until `task setup`.
- The gate does not build the Docker image and does not apply SQL as its own step. It also does not run `task test:fuzz`. That task is `go test ./internal/policy/ -fuzz=FuzzClean -fuzztime=20s`. `go test` still executes the `FuzzClean` seed corpus.

## Verify

`task check` exits 0. If you care about CI's format step specifically:

```bash
gofmt -l ./cmd ./internal ./tests ./web
```

That prints nothing.

## Debug

- lint timeout: `.golangci.yml` sets `run.timeout` to 5m.
- `TestLoadDefaults` fails only in your shell: unset `CONTEXTPORT_*` and rerun.
- Template or embed failure: `NewHandler` panics during tests. The panic text is the parse error.
- Integration test hang: `tests/integration` starts `httptest.NewServer` and must `Close` it. It does not bind `:8080`.

## Update Scaffold

- `.pattern/context/setup.md` — if a task or tool install step changed
- `.pattern/context/conventions.md` — if test layout or lint rules changed
- `.pattern/ROUTER.md` — command table
