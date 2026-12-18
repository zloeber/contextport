# ADR 0007: Local workspace gateway

- Status: Accepted
- Date: 2026-12-16
- Supersedes: the GitHub-as-source requirements in ADR 0003 and ADR 0004

## Context

ContextPort published a private GitHub repository with a server token and a read-only capability URL. The machine that runs the process should own the Git working tree. A remote agent may inspect that tree and propose full-file replacements. The process enforces the boundary. It is not a remote Git client, a GitHub proxy, or a general-purpose filesystem server.

ADR 0003 required GitHub reads to start from the copied gh-relay client. ADR 0004 pinned a publication to one GitHub repository and branch and copied that client. Those source requirements do not match a local working tree. ADR 0006, the optional Cloudflare tunnel, stays.

## Decision

One configured directory is the content source. It is a normal Git working tree or a linked worktree. The operator sets `CONTEXTPORT_WORKSPACE` or registers the directory on the loopback dashboard. A remote request cannot add or switch a root.

There is no GitHub content client and no GitHub token setting. GitHub Actions, release binaries, and GitHub Pages stay. They distribute the binary.

The loopback listener registers workspaces, mints and revokes capabilities, approves change sets, and keeps the tunnel routes. The guest listener serves static files, the read-only `/s/{token}/` browser, and bearer `/api/v1`. Login, dashboard, health, registration, and approval are absent from the guest listener.

The HTML browser uses `/s/{token}/api/tree` and `/api/blob` for a `read` capability. A `propose` or `apply` capability opens `/s/{token}/` as instructions for a chat that cannot set an Authorization header, and that chat calls `/s/{token}/api/v1` with the token in the path. `/browse` stays read-only. Bearer `/api/v1` stays for agents that can set the header. `/api/commits` is not registered.

Agents use `Authorization: Bearer` on `/api/v1` for read, change sets, validate, diff, and apply. The default scope is `read`. `propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. `apply` defaults to 1 hour and maxes at 24 hours. Other scopes keep 1 hour, 8 hours, 24 hours, and 7 days.

The request body limit is 4 MiB (`CONTEXTPORT_MAX_REQUEST_BYTES`, `Server.MaxRequestBytes`).

Git metadata uses a fixed argument list and a cleared execution environment. The commands are `rev-parse` and `status`. The remote agent never receives Git credentials or a Git write command. Apply replaces files with a temp file and `rename`.

A capability is bound to one workspace. A change set created under another workspace is HTTP 404.

## Consequences

- This is a breaking cut. Main does not keep a GitHub read mode beside the local tree. Existing capability links from the GitHub publication tables stop resolving.
- Path policy, secret scanning, sessions, and the tunnel still start from the adapted gh-relay sources named in ADR 0003 and ADR 0006. The GitHub client does not.
- Operators who want a public agent URL still use the ADR 0006 tunnel or a non-loopback bind with `CONTEXTPORT_OPERATOR_TOKEN`. The guest listener now also serves `/api/v1`.
- SQLite remains the only database. Staged bytes live under the data directory, outside the repository.
