---
name: reuse-gh-relay
tags: [gh-relay, reuse, publication]
---

# Reuse gh-relay

## Context

Use this before adding a tunnel or another gh-relay behavior that is not already in this repo. Filter, secret scanning, sessions, and the quick tunnel are already adapted (ADR 0003, ADR 0006). The content source is the local Git working tree in `internal/workspace` (ADR 0007). Do not copy a GitHub client back in. [gh-relay](https://github.com/soub4i/gh-relay) keeps the rest under `internal/`, so new copies are source adaptations.

gh-relay packages on `main`:

| Need | Upstream path |
|------|----------------|
| Allow/deny globs; deny wins | `internal/filter` |
| Pre-share path and content scan | `internal/secretscan` |
| GET-only API, passcode, audit, embedded browser | `internal/server` |
| Session cookie / access code | `internal/session` |
| Cloudflare, ngrok, or none | `internal/tunnel` |

Upstream `internal/github` is a GitHub content client. ContextPort does not use it. Reads and writes go through `internal/workspace` and `internal/changeset`.

## Steps

1. Read ADR 0003 and the upstream package plus its `_test.go` files. Do not redesign from the README alone.
2. Copy the smallest set of files that satisfy the feature. Leave tunnel, CLI flags (`cmd/share.go`), and `internal/server/spa.go` upstream unless the task is the guest browser or a tunnel.
3. Place them in a matching `internal/<name>` package. Keep operator routes in `internal/server` separate from publication handlers.
4. Fix imports to `github.com/zloeber/contextport/...`. Switch logging to the process `slog` logger. Read settings through `internal/config` (`CONTEXTPORT_*`), not `GH_RELAY_*` or CLI flags.
5. Keep tests. Replace process-local passcode checks with the capability rules in `docs/security/publication-security.md` when the feature is a durable publication: scoped, expiring, revocable, stored hashed, audited.
6. Keep the upstream MIT copyright notice on copied files.
7. Do not add `github.com/soub4i/gh-relay` to `go.mod`. `internal/` cannot be imported. Do not add a GitHub SDK or a GitHub token setting.

## Gotchas

- gh-relay is one ephemeral share that ends on Ctrl+C. ContextPort publications must still work after restart, which means storage gh-relay deliberately does not have.
- Upstream GET-only handlers return 405 for other methods before session checks. Preserve that on publication routes.
- Path filters apply to listings and blob reads. A blob request must match the allowed path, not only a caller-supplied SHA.
- Secret scan output includes path, type, severity, and rule name, never matched secret values.
- The embedded SPA is the guest browser. It is not the operator dashboard (`web/templates/index.tmpl`).
- Upstream Go is 1.22.12. This repo is 1.24.0. Compile copied code here rather than assuming it is drop-in.

## Verify

```bash
go test -race ./internal/filter/... ./internal/secretscan/... ./internal/session/... ./internal/workspace/...
task check
```

Adjust the package list to what you actually copied. `task check` must pass. `go.mod` still has no requirement on `github.com/soub4i/gh-relay`.

## Debug

- Import errors for `github.com/soub4i/gh-relay/...` mean the copy was not re-homed.
- 404 on a publication path usually means it was registered on `GET /`'s exact-match handler. See `add-http-route`.
- Guest responses that include the operator nav mean publication was rendered through `index.tmpl`.

## Update Scaffold

- `.pattern/context/architecture.md` — packages now present and the request path
- `.pattern/context/stack.md` — if a dependency was actually required
- `.pattern/context/decisions.md` — if a gh-relay behavior was rejected
- `.pattern/ROUTER.md` — current state, once a package has landed
- `.pattern/patterns/INDEX.md` — if this pattern was split by package
