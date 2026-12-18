# ADR 0008: Proposal gateway and workspace endpoints

- Status: Accepted
- Date: 2026-12-17
- Related: ADR 0002 (no MCP coupling), ADR 0007 (local workspace)

## Context

A remote agent needs to submit a complete set of file creates and replacements to one local Git working tree. It must not need a GitHub token, a Git write command, or a hand-pasted `CONTEXTPORT-FILE` block. Several agents may use the same workspace at once. Each agent needs its own identity, secret, permission set, and audit trail. They must not share a mutable branch or one another's credentials.

The process already has bearer `/api/v1`, hashed capabilities, change sets, and one path policy. ADR 0002 keeps the product free of an MCP server.

## Decision

An endpoint is a capability with a stable id, a display name, a description, a permission set, optional relative path prefixes, an expiry, and a token hash. The raw token is shown once. Rotation replaces the hash. Revocation and expiry make the old secret fail on the next request. Existing capabilities with an empty permission column keep their scope: `read`, `propose` (read, propose, and inspect own proposals), or `apply` (those, plus apply). A new endpoint defaults to `read`. `apply` is off unless the operator checks it.

Permissions are `read`, `propose`, `inspect_proposals`, and `apply`. `inspect_all` adds workspace-wide proposal inspection and does not grant apply. An endpoint cannot change its own permissions or another endpoint's token. Path prefixes can only narrow the workspace policy.

`POST /api/v1/proposals` stores one immutable proposal. The body is JSON and contains every file. The same call is available at `/s/{token}/api/v1/proposals` for a client that cannot set a header. Creating a proposal does not write the work tree. `GET` lists, inspects, and reports status. `POST .../validate` rechecks and does not change the stored bytes. `POST .../apply` is the only agent call that writes files, and only when that endpoint's permission and the existing approval rule allow it. `propose` still waits for loopback approval. `apply` may apply a validated proposal without that approval.

A proposal is a sealed change set. It keeps the submitted bytes, the expected SHA-256 of each replaced file, and the Git `HEAD` at creation. SHA-256 here is the hash of the file bytes. It is not a Git blob id. A later edit to the work tree does not rewrite the proposal. Apply fails when the current bytes do not match the expected hash. Two proposals that touch one path are both kept and each names the other. Neither is chosen automatically.

The same path policy covers reads, scans, and proposal checks: clean, mandatory deny, `.gitignore`, operator globs, symlink containment, size, binary rejection, and the secret scan. Mandatory deny now also covers dependency caches, virtual environments, build outputs, temporary directories, tool caches, and ContextPort's private directory names. A negated `.gitignore` rule cannot restore those paths. Writes also reject a symlink target and a symlink in a parent directory. Idempotency keys are unique per endpoint. The body limit stays 4 MiB. One proposal holds at most 20 files.

There is no MCP server in this process. A later adapter would call the proposal service. It would not grow a second policy or a second credential store.

## Consequences

- Operators register, rotate, and revoke endpoints on the loopback dashboard. The secret is not stored and is not returned by later API calls.
- Agents that can set `Authorization: Bearer` use `/api/v1/proposals`. Chats that can only open a URL keep the existing guide and `CONTEXTPORT-FILE` paste path.
- A proposal-only endpoint cannot apply until the operator approves it. Approval stays on the loopback listener.
- Capabilities remain revocable and expiring. They are not burn-after-read.
- Reads may still follow a symlink that stays inside the workspace root. That is the existing read behavior. Writes do not.
