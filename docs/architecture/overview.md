# Architecture Overview

ContextPort is one Go binary with SQLite and a local Git working tree. GitHub is not a content source. ADR 0007 records that cut. ADR 0006, the optional tunnel, stays.

## Current implemented slice

- `cmd/contextport`: process entrypoint.
- `internal/config`: validated runtime configuration. No GitHub token.
- `internal/app`: lifecycle, SQLite open, workspace registration, both listeners, graceful shutdown.
- `internal/store`: workspaces, hashed capabilities, change sets, audit events.
- `internal/policy`, `internal/workspace`, `internal/changeset`, `internal/proposal`: path policy, local reads, full-file apply, and sealed multi-file proposals.
- `internal/filter` and `internal/secretscan`: adapted from gh-relay.
- `internal/server`: operator dashboard, guest HTML, bearer `/api/v1`, health endpoints, guest listener.
- `internal/tunnel`: optional `cloudflared` quick and named tunnels.
- `web/`: operator dashboard and guest file browser.

The HTML browser uses `/s/{token}/api/tree` and `/api/blob` for a `read` capability. Agents use `Authorization: Bearer` on `/api/v1`. `propose` applies only after loopback approval. `apply` can apply a validated change set without that approval. The remote agent never receives Git credentials or a Git write command.

## Target layering

- Dashboard and approval on the loopback listener.
- Guest browser (`/s/{capability}/...`) and bearer `/api/v1` on the guest listener.
- Policy, workspace, change set, and capability services.
- Adapters for local git, SQLite, the filesystem, and the optional tunnel.

Path filtering, secret scanning, and the Cloudflare quick tunnel are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See ADR 0003 and ADR 0006. Snapshots and analysis are still ahead.
