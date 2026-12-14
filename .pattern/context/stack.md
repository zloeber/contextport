---
title: Stack
updated: 2026-12-13
---

# Stack

## Language and module

| Piece | Value |
|-------|--------|
| Module | `github.com/zloeber/contextport` |
| Go | 1.26.12 (`go.mod`, `.mise.toml`, `golang:1.26.12`) |
| Dependencies | `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`) |
| HTTP | `net/http` ServeMux |
| HTML | `html/template` via `embed.FS` in `web/templates.go` |
| Logs | `log/slog` JSON to stdout |
| Config | `os.LookupEnv` plus typed defaults in `internal/config` |

gh-relay remains a reference tree, not a Go dependency. Copied files build with this module's Go version.

## Tools

| Tool | Role | Pin |
|------|------|-----|
| mise | installs Go, task, golangci-lint, pre-commit | `.mise.toml` (`task`, `golangci-lint`, and `pre-commit` are `latest`) |
| Task | `Taskfile.yml` | task CLI |
| golangci-lint | errcheck, govet, staticcheck, ineffassign | `.golangci.yml`, 5m timeout |
| govulncheck | `task check` and CI | installed by `task tools` |
| pre-commit | local `gofmt -w` and `go test ./...` | `.pre-commit-config.yaml` |
| Docker | optional image | `golang:1.26.12` build, `gcr.io/distroless/static-debian12` runtime, `CGO_ENABLED=0` |

## Not in the binary

No GitHub SDK and no frontend build. The dashboard and guest browser are embedded HTML, CSS, and a small script. SQLite is the only third-party runtime dependency.
