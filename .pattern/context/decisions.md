---
title: Decisions
updated: 2026-12-14
---

# Decisions

Source text is `docs/decisions/`. This file is the index agents should update when a decision changes.

## 2026-12-13 — Modular monolith baseline

**Status:** Accepted (ADR 0001)
**Decision:** One Go binary, SQLite metadata, filesystem artifacts, package boundaries that can split later.
**Current gap:** snapshots are not stored. SQLite is opened for repositories, hashed capabilities, and audit events.

## 2026-12-13 — gh-relay reference review

**Status:** Partially superseded by ADR 0003 (ADR 0002)
**Still in force:** HTTP-first sharing, read-only repository views, server-side filtering before exposure, no MCP coupling, capability lifecycle stronger than a shared passcode, operator dashboard separate from the external API, provenance on published output.
**Superseded:** "implement independently" and "avoid direct dependency on its internal design."

## 2026-12-13 — Reuse gh-relay when a feature needs it

**Status:** Accepted (ADR 0003)
**Context:** gh-relay already implements read-only GitHub sharing in stdlib Go. ADR 0002 treated that as ideas only. The project direction is to use that code when the feature needs it.
**Decision:** Copy the smallest useful gh-relay packages and their tests. Do not `go get` the module (`internal/` is unimportable). Do not copy packages the current change does not use. Adapt copies to slog, `CONTEXTPORT_*` config, and the operator/publication split. Keep the MIT copyright notice.
**Copied:** `internal/filter`, the GitHub read client, and `internal/secretscan`. The guest UI and operator dashboard are local. Tunnels are not copied.

## 2026-12-13 — Publication slice

**Status:** Accepted (ADR 0004)
**Decision:** SQLite via `modernc.org/sqlite`. Capabilities are random, shown once, stored as SHA-256. High-severity scan findings block publication. Loopback may run without an operator token. Any other bind, including the container, requires one. Demo mode serves `contextport/handbook`. Merges to `main` cross-publish a multi-arch GHCR image and tag with go-semantic-release. That tag also gets four release binaries and `SHA256SUMS`. Guest access is time-limited, not one-time.
**Do not inherit blindly:** process-local expiry as the only access control, tunnel-by-default, a guest SPA as the operator dashboard, or writing nothing down when ContextPort needs snapshots and audit history.

## 2026-12-14 — Cloudflare tunnel

**Status:** Accepted (ADR 0006)
**Decision:** Optional `off`, `quick`, or `named` Cloudflare tunnel. A second loopback listener serves guest routes and static files. `cloudflared` is spawned against that listener. The dashboard can stop and start the configured mode. The token is not logged. Ngrok and the distroless image stay as they are.
**Spec:** `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`

## Template

**Status:** Accepted | Superseded | Proposed
**Context:** What problem this solved.
**Decision:** What was chosen.
**Consequences:** What later changes must respect.
