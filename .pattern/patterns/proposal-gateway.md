---
name: proposal-gateway
tags: [proposal, endpoint, security]
---

# Proposal gateway

## Context

A proposal is a sealed change set. An endpoint is a named capability. Both go through `internal/proposal` and the existing path policy. Do not add a second workspace root, a second token store, or an MCP server.

## Steps

1. Keep operator create, rotate, permission, approve, and discard routes on the loopback mux.
2. Register bearer routes and the matching `/s/{token}/api/v1` routes together. `GET` must not write files or change stored proposal bytes.
3. Check the permission on the server for every call. `apply` is not implied by `propose` on a new endpoint. Path prefixes only narrow access.
4. Reject a sealed proposal from `Stage`. Store the submitted bytes and the expected SHA-256. Do not rewrite them when the work tree changes.
5. Run `policy.Clean`, mandatory deny, gitignore, operator policy, and the symlink-parent check before accepting a file. A negated gitignore rule does not lift a hard deny.

## Verify

```bash
go test -race ./internal/proposal/ ./internal/changeset/ ./internal/server/ -count=1
```

Create a proposal and confirm the work tree is unchanged. `GET` the proposal, then change the file, and confirm the stored base hash is unchanged and apply does not write the stale bytes.
