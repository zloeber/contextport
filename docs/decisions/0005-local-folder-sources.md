# ADR 0005: Local folder sources

- Status: Proposed
- Date: 2026-12-14

## Context

Publications address a GitHub repository as `owner/name`. An operator also needs to publish a folder on the machine running ContextPort, whether or not that folder is a git checkout. Cloudflare tunnel integration is the next change. This decision is recorded now so the folder work can resume after that integration is on `main`.

## Decision

Defer implementation until the Cloudflare tunnel integration has landed. The approved direction is recorded in `docs/superpowers/specs/2026-12-14-local-folders-design.md`:

- One process serves GitHub repositories and local folders. Demo mode stays handbook-only.
- Each repository row records a source of `github` or `local`, and local rows store an absolute path.
- Local reads are the live working tree, including uncommitted and untracked files. A checkout also exposes commit history. Gitignored paths and `.git` are omitted. Allow, deny, and the secret scan stay in force.
- The operator may enter any path. Guest reads stay inside that directory.
- The local reader is pure Go. `go-git` supplies ignore rules and history so the distroless image stays a static binary.

Data flow, error handling, and tests are not specified yet. Resume with those sections. Do not fold this work into the tunnel change.

## Consequences

- The tunnel integration leaves publication sources as GitHub or the demo handbook.
- An existing SQLite file must gain the new columns without treating current rows as local paths.
- `go-git` belongs to the later implementation, not to this record.
