---
title: Setup
updated: 2026-12-16
---

# Setup

## Prerequisites

- [mise](https://mise.jdx.dev/)
- Docker, only for `task docker:build`
- A local Git working tree for `CONTEXTPORT_WORKSPACE`. A checkout of [gh-relay](https://github.com/soub4i/gh-relay) is only for adapting filter, secret-scan, session, or tunnel source. It is not a module dependency, not a submodule, and not a content source.

## Bootstrap and run

```bash
mise install
task setup
task dev
```

Open http://127.0.0.1:8080. `task dev` is `go run ./cmd/contextport`.

Point the process at a directory with `CONTEXTPORT_WORKSPACE=/absolute/path/to/repo`, or register that directory from the loopback dashboard. There is no GitHub token setting.

A released binary is installed with `sh install.sh`. It fetches `https://github.com/zloeber/contextport/releases/latest/download/contextport-{linux|darwin}-{amd64|arm64}` and checks `SHA256SUMS`. GitHub Actions, those release binaries, and GitHub Pages distribute ContextPort. Pages publishes the README from `main` when Pages is enabled. This private repository's plan does not include Pages; a public repository or GitHub Pro does. The Pages workflow still builds the site.

## Environment

| Variable | Default | Notes |
|----------|---------|--------|
| `CONTEXTPORT_LISTEN_ADDR` | `127.0.0.1:8080` | Empty string fails `Validate` |
| `CONTEXTPORT_DATA_DIR` | `./data` | Staging directories live here, mode `0700`, outside the work tree |
| `CONTEXTPORT_DATABASE_PATH` | `./data/contextport.db` | SQLite. Opened by `internal/app`. When unset, it is `contextport.db` inside `CONTEXTPORT_DATA_DIR` |
| `CONTEXTPORT_WORKSPACE` | empty | Local Git working tree. Stored as an absolute path. Empty leaves registration to the dashboard |
| `CONTEXTPORT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `CONTEXTPORT_MAX_REQUEST_BYTES` | `4194304` | 4 MiB. `Server.MaxRequestBytes`. Must be a positive int64 |
| `CONTEXTPORT_MAX_FILE_BYTES` | `1048576` | Files over this size are rejected |
| `CONTEXTPORT_OPERATOR_TOKEN` | empty | Required off loopback |
| `CONTEXTPORT_DEMO` | `false` | `true` creates a temporary Git tree with the handbook and registers it |
| `CONTEXTPORT_SCAN_CONTENT` | `true` | Content rules during scan and publish |
| `CONTEXTPORT_HONOR_GITIGNORE` | `true` | Last matching gitignore rule wins. It cannot revive a mandatory deny |
| `CONTEXTPORT_ALLOW_VCS_METADATA_WRITES` | off | `1` allows create and replace of `.gitignore` and `.gitattributes`. Mandatory deny still wins |
| `CONTEXTPORT_TUNNEL` | `off` | `off`, `quick`, or `named`. Empty string fails `Validate` |
| `CONTEXTPORT_TUNNEL_TOKEN` | empty | Required for `named`. Not logged |
| `CONTEXTPORT_TUNNEL_HOSTNAME` | empty | Required for `named`. DNS name, no scheme or path |
| `CONTEXTPORT_TUNNEL_LISTEN` | `127.0.0.1:8081` | Loopback, and different from the main listen address, when the mode is `quick` or `named` |

`quick` and `named` spawn `cloudflared` against the guest listener. That listener serves `/s/`, `/static/`, and bearer `/api/v1`. It does not serve `/`, `/login`, `/healthz`, `/readyz`, `/repos`, `/workspaces`, or `/changesets/{id}/approve`. The image does not contain `cloudflared`. `off` ignores the token, hostname, and guest listen address.

Timeouts (`ReadTimeout` 10s, `WriteTimeout` 30s, `IdleTimeout` 60s, `ShutdownTimeout` 10s) come from `config.Default` and have no env vars.

`Load` calls `Validate`. Invalid log level or a non-integer max-bytes value returns an error and the process exits 1.

The image (`Dockerfile`) listens on 8080 inside the container only if `CONTEXTPORT_LISTEN_ADDR` is set to a non-loopback address such as `0.0.0.0:8080`. The image does not set that variable.

## Verify

```bash
task check
```

That runs `task fmt`, `task lint`, `task test`, and `govulncheck ./...`. `task test` is `test:unit` then `test:integration`. `task test:fuzz` runs `go test ./internal/policy/ -fuzz=FuzzClean -fuzztime=20s` and is not part of `task check`. `task setup` installs govulncheck. golangci-lint comes from mise.

`task docs` only checks that README, architecture overview, threat model, and setup doc exist.
