# ADR 0003: Reuse gh-relay When a Feature Needs It

- Status: Accepted. The GitHub-as-source requirements are superseded by ADR 0007. Path policy, secret scanning, sessions, and tunnels stay.
- Date: 2026-12-13
- Supersedes: the independence decision in ADR 0002

## Context

[gh-relay](https://github.com/soub4i/gh-relay) is a small MIT-licensed Go program that already implements read-only GitHub sharing: a stdlib GitHub client, allow/deny path policy, pre-share secret scanning, a GET-only HTTP API, passcode sessions, audit logging, an embedded file browser, and optional Cloudflare or ngrok tunnels.

ContextPort is a self-hosted publishing gateway, not a one-shot `share` CLI. ADR 0002 correctly lists constraints gh-relay does not meet (durable capabilities, operator/guest separation, provenance, no MCP coupling). It went too far by requiring a from-scratch implementation.

gh-relay's `go.mod` has no third-party requirements. Its implementation is under `internal/`, so `github.com/soub4i/gh-relay` cannot be imported.

## Decision

When a ContextPort feature needs behavior gh-relay already has, copy the smallest set of those packages and their tests into this repo and adapt them. Do not import the module, and do not vendor packages the current feature does not use.

Keep these ADR 0002 constraints:

1. Do not couple ContextPort to MCP or other agent-specific integrations.
2. Publication capabilities need scope, expiry, revocation, and audit beyond a process-local passcode.
3. Keep the operator dashboard and management API separate from the external publication surface.
4. Keep repository access read-only for published views, and filter paths on the server before exposure.
5. Preserve provenance on published responses and snapshot artifacts.
6. Retain the upstream MIT copyright notice on copied files.

Phase 0 does not need this yet. Health endpoints and the dashboard shell stay local code.

## Consequences

- Path policy, secret scanning, guest browsing, sessions, and optional tunnels should start from gh-relay instead of a new design. GitHub reads are superseded by ADR 0007.
- Copied code must be adapted to `log/slog`, `CONTEXTPORT_*` configuration, and this repo's package layout.
- Ephemeral tunnel-and-exit behavior stays optional. Durable publications are a ContextPort concern gh-relay does not solve.
