# ADR 0004: Publication Slice

- Status: Accepted. The GitHub-as-source requirements are superseded by ADR 0007. SQLite, hashed capabilities, the operator token rule, demo mode, and release distribution stay.
- Date: 2026-12-13

## Context

Phase 0 could start and report health, and it could not publish anything. The next slice needs a read-only guest view, a durable capability, secret scanning, and a build that stays static across architectures.

## Decision

- Store repositories, hashed capabilities, and access events in SQLite through `modernc.org/sqlite`, so `CGO_ENABLED=0` builds remain portable.
- Copy gh-relay's path filter, GitHub client, and secret scanner. The guest browser and operator dashboard are ContextPort pages.
- A publication is pinned to one repository and branch. The raw capability is shown once and stored as a SHA-256 hash. Expiry and revocation both make the link unusable.
- High-severity secret findings on the visible tree block publication.
- `CONTEXTPORT_OPERATOR_TOKEN` is required when the listen address is not loopback. Loopback without a token stays open for local use.
- `CONTEXTPORT_DEMO=1` serves the built-in `contextport/handbook` repository.
- Release builds are cross-compiled for linux/darwin and amd64/arm64. Merges to `main` publish a multi-arch image to GHCR and cut a semantic-release tag from conventional commits.

ADR 0007 supersedes the GitHub client and the pin to a GitHub repository. Those requirements are not in force. The content source is a local Git working tree.

## Consequences

- The Docker image listens on `0.0.0.0:8080` and will not start until an operator token is set.
- Guest URLs contain the capability. Access logs store `/s/:token/...` instead of the raw value.
- Go is 1.26 because the SQLite driver requires it.
