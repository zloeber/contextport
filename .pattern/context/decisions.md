---
title: Decisions
updated: 2026-12-17
---

# Decisions

Source text is `docs/decisions/`. This file is the index agents should update when a decision changes.

## 2026-12-13 — Modular monolith baseline

**Status:** Accepted (ADR 0001)
**Decision:** One Go binary, SQLite metadata, filesystem artifacts, package boundaries that can split later.
**Current gap:** snapshots are not stored. SQLite stores workspaces, hashed capabilities, change sets, and audit events.

## 2026-12-13 — gh-relay reference review

**Status:** Partially superseded by ADR 0003 (ADR 0002)
**Still in force:** HTTP-first sharing, server-side filtering before exposure, no MCP coupling, capability lifecycle stronger than a shared passcode, operator dashboard separate from the guest listener, provenance on published output.
**Superseded:** "implement independently" and "avoid direct dependency on its internal design." Read-only GitHub views are superseded by ADR 0007.

## 2026-12-13 — Reuse gh-relay when a feature needs it

**Status:** Accepted. GitHub-as-source requirements superseded by ADR 0007 (ADR 0003)
**Context:** gh-relay already implements path policy, secret scanning, sessions, and an optional tunnel in stdlib Go. ADR 0002 treated that as ideas only.
**Decision:** Copy the smallest useful gh-relay packages and their tests. Do not `go get` the module (`internal/` is unimportable). Do not copy packages the current change does not use. Adapt copies to slog, `CONTEXTPORT_*` config, and the operator/guest split. Keep the MIT copyright notice.
**Copied:** `internal/filter`, `internal/secretscan`, `internal/session`, and the quick tunnel. The GitHub read client is not a content source and is not in this tree. The guest UI and operator dashboard are local.

## 2026-12-13 — Publication slice

**Status:** Accepted. GitHub-as-source requirements superseded by ADR 0007 (ADR 0004)
**Decision:** SQLite via `modernc.org/sqlite`. Capabilities are random, shown once, stored as SHA-256, and bound to one workspace. High-severity scan findings block the read and the staged write. Loopback may run without an operator token. Any other bind, including the container, requires one. Demo mode registers a temporary Git working tree that contains the handbook. Merges to `main` cross-publish a multi-arch GHCR image and tag with go-semantic-release. That tag also gets four release binaries and `SHA256SUMS`. Guest access is time-limited, not one-time.
**Do not inherit blindly:** process-local expiry as the only access control, tunnel-by-default, a guest SPA as the operator dashboard, or a GitHub repository as the content source.

## 2026-12-14 — Cloudflare tunnel

**Status:** Accepted (ADR 0006). Stays. Not superseded by ADR 0007.
**Decision:** Optional `off`, `quick`, or `named` Cloudflare tunnel. A second loopback listener serves the guest surface. `cloudflared` is spawned against that listener. The dashboard can stop and start the configured mode. The token is not logged. Ngrok and the distroless image stay as they are.
**Spec:** `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`

## 2026-12-16 — Local workspace gateway

**Status:** Accepted (ADR 0007)
**Decision:** The content source is one local Git working tree. There is no GitHub token setting and no second mode that keeps GitHub reads. Agents use `Authorization: Bearer` on `/api/v1`. The HTML browser stays `/s/{token}/api/tree` and `/api/blob` for a `read` capability. `propose` applies only after loopback approval. `apply` can apply a validated change set without that approval, defaults to 1 hour, and maxes at 24 hours. The request body limit is 4 MiB. The remote agent never receives Git credentials or a Git write command.
**Supersedes:** the GitHub-as-source requirements in ADR 0003 and ADR 0004. ADR 0006 stays.
**Spec:** `docs/superpowers/specs/2026-12-16-local-workspace-design.md`

## 2026-12-17 — Proposal gateway and workspace endpoints

**Status:** Accepted (ADR 0008)
**Context:** Several remote agents need to submit one multi-file change set to the same local workspace without GitHub, a shared token, or a pasted `CONTEXTPORT-FILE` block.
**Decision:** An endpoint is a named capability with its own secret, permission set, and optional path prefixes. `POST /api/v1/proposals` stores a sealed change set and does not apply it. `propose` still needs loopback approval. `apply` stays explicit. The existing path policy, plus hard-deny of caches and generated trees, covers every endpoint. There is no MCP server.
**Consequences:** Legacy empty permission columns keep the old `read`, `propose`, and `apply` scopes. New endpoints default to `read`.
**Spec:** `docs/decisions/0008-proposal-gateway.md`

## 2026-12-17 — Chat link for propose and apply

**Status:** Accepted. Narrows the `/s/` rule in ADR 0007.
**Context:** A normal ChatGPT session can open a URL. It cannot send `Authorization: Bearer`, so a propose credential looked like an API it had no tool for.
**Decision:** `GET /s/{token}/` for `propose` and `apply` is an HTML page a browser can read. The file list and each file are HTML links, not a JSON API. A chat that cannot send requests replies with `CONTEXTPORT-FILE` blocks, and the operator stages that reply. Bearer `/api/v1` stays for agents that can set a header. `/browse` stays `read` only. Logs still redact `/s/{token}/`.
**Consequences:** A write capability pasted as a URL is usable by a chat that can only open pages. Treat that URL as the secret.

## Template

**Status:** Accepted | Superseded | Proposed
**Context:** What problem this solved.
**Decision:** What was chosen.
**Consequences:** What later changes must respect.
