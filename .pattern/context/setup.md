---
title: Setup
updated: 2026-12-14
---

# Setup

## Prerequisites

- [mise](https://mise.jdx.dev/)
- Docker, only for `task docker:build`
- A checkout of [gh-relay](https://github.com/soub4i/gh-relay) when adapting its source. It is not a module dependency and is not a submodule of this repo.

## Bootstrap and run

```bash
mise install
task setup
task dev
```

Open http://127.0.0.1:8080. `task dev` is `go run ./cmd/contextport`.

A released binary is installed with `sh install.sh`. It fetches `https://github.com/zloeber/contextport/releases/latest/download/contextport-{linux|darwin}-{amd64|arm64}` and checks `SHA256SUMS`. GitHub Pages publishes the README from `main` when Pages is enabled. This private repository's plan does not include Pages; a public repository or GitHub Pro does. The Pages workflow still builds the site.

## Environment

| Variable | Default | Notes |
|----------|---------|--------|
| `CONTEXTPORT_LISTEN_ADDR` | `127.0.0.1:8080` | Empty string fails `Validate` |
| `CONTEXTPORT_DATA_DIR` | `./data` | Unused by the server today |
| `CONTEXTPORT_DATABASE_PATH` | `./data/contextport.db` | Unused by the server today |
| `CONTEXTPORT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `CONTEXTPORT_MAX_REQUEST_BYTES` | `1048576` | Must be a positive int64 |
| `GITHUB_TOKEN` | empty | Read access for real repositories. Used when `CONTEXTPORT_GITHUB_TOKEN` is unset |
| `CONTEXTPORT_GITHUB_TOKEN` | empty | Overrides `GITHUB_TOKEN` when set |
| `CONTEXTPORT_OPERATOR_TOKEN` | empty | Required off loopback |
| `CONTEXTPORT_DEMO` | `false` | `true` serves `contextport/handbook` |
| `CONTEXTPORT_SCAN_CONTENT` | `true` | Content rules during scan and publish |
| `CONTEXTPORT_TUNNEL` | `off` | `off`, `quick`, or `named`. Empty string fails `Validate` |
| `CONTEXTPORT_TUNNEL_TOKEN` | empty | Required for `named`. Not logged |
| `CONTEXTPORT_TUNNEL_HOSTNAME` | empty | Required for `named`. DNS name, no scheme or path |
| `CONTEXTPORT_TUNNEL_LISTEN` | `127.0.0.1:8081` | Loopback, and different from the main listen address, when the mode is `quick` or `named` |

`quick` and `named` spawn `cloudflared` against the guest listener. That listener serves guest routes and static files. The image does not contain `cloudflared`. `off` ignores the token, hostname, and guest listen address.

Timeouts (`ReadTimeout` 10s, `WriteTimeout` 30s, `IdleTimeout` 60s, `ShutdownTimeout` 10s) come from `config.Default` and have no env vars.

`Load` calls `Validate`. Invalid log level or a non-integer max-bytes value returns an error and the process exits 1.

The image (`Dockerfile`) listens on 8080 inside the container only if `CONTEXTPORT_LISTEN_ADDR` is set to a non-loopback address such as `0.0.0.0:8080`. The image does not set that variable. It also does not copy `migrations/`.

## Verify

```bash
task check
```

That runs `task fmt`, `task lint`, `task test`, and `govulncheck ./...`. `task setup` installs govulncheck. golangci-lint comes from mise.

`task docs` only checks that README, architecture overview, threat model, and setup doc exist.
