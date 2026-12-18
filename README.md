# ContextPort

ContextPort is a local gateway for one Git working tree. It provides:

- A loopback operator dashboard that registers that tree and mints capabilities.
- A guest listener a remote agent calls with `Authorization: Bearer` on `/api/v1`.
- A read-only HTML browser at `/s/{token}/` for a `read` capability.

## Problem Statement

I wanted select context from a local Git working tree brought into chats with online AI providers for a short period of time. The files stay on this machine. GitHub is not a content source.

## Usage

A `read` or `propose` capability lasts 1 hour, 8 hours, 24 hours, or 7 days. `apply` defaults to 1 hour and maxes at 24 hours. The operator can revoke a capability immediately. After expiry or revocation it behaves as if it does not exist. The secret is shown once and stored only as a SHA-256 hash. There is no burn-after-read.

```mermaid
sequenceDiagram
    participant Operator
    participant ContextPort
    participant Workspace as Local Git working tree
    participant Agent as Remote agent

    Operator->>ContextPort: Point at a local Git working tree
    ContextPort->>Workspace: Read the working tree
    ContextPort->>ContextPort: Filter paths and scan
    Operator->>ContextPort: Mint a bearer capability
    ContextPort-->>Operator: Show the raw secret once
    Agent->>ContextPort: Authorization Bearer on /api/v1
    ContextPort->>Workspace: Read permitted files
    ContextPort-->>Agent: Filtered files only
    Note over ContextPort,Agent: Expiry or revoke makes the same capability fail
```

The operator points ContextPort at a local Git working tree with `CONTEXTPORT_WORKSPACE` or the dashboard. A remote agent sends `Authorization: Bearer` on `/api/v1` for read, change sets, validate, diff, and apply.

The HTML browser still uses `/s/{token}/api/tree` and `/api/blob` for a `read` capability. A `propose` or `apply` capability opens `/s/{token}/` as a page a chat can follow, and calls `/s/{token}/api/v1` with the token in the path. `/browse` stays read-only. `/api/commits` is gone.

`propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. The default scope is `read`.

The request body limit is 4 MiB (`CONTEXTPORT_MAX_REQUEST_BYTES` / `MaxRequestBytes`). There is no GitHub token setting. The remote agent never receives Git credentials or a Git write command.

## Current status

The operator registers a local directory and creates a revocable capability. Guests with a `read` capability open `/s/{capability}/` for a reading guide and `/s/{capability}/browse` for the file browser. Agents use bearer `/api/v1`. Path filtering and secret scanning are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See `docs/decisions/0007-local-workspace.md`.

Try the built-in handbook:

```bash
task dev:demo
```

`task dev:demo` sets `CONTEXTPORT_DEMO=1`. That creates a temporary Git working tree, commits the handbook, and registers that directory. Then open <http://127.0.0.1:8080>.

For a real tree, set `CONTEXTPORT_WORKSPACE` to the local directory and leave demo mode off. A non-loopback bind, including the container image, also requires `CONTEXTPORT_OPERATOR_TOKEN`.

GitHub Actions, release binaries, and GitHub Pages distribute ContextPort. They do not supply repository content.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/zloeber/contextport/main/install.sh | sh
```

The script downloads the latest GitHub release binary for this machine (Linux or macOS, amd64 or arm64), checks `SHA256SUMS`, and installs `contextport`. Online AI products cannot open a loopback address, so a link meant for ChatGPT or Claude needs a reachable bind and `CONTEXTPORT_OPERATOR_TOKEN`.

## For agents

Skills in this repo tell an agent how to use ContextPort for the person in the chat:

- [Read a publication URL](.agents/skills/use-contextport/SKILL.md)
- [Install and run the gateway](.agents/skills/operate-contextport/SKILL.md)

The project site is built from this README on every pull request and published from `main` with GitHub Pages. Pages for a private repository needs GitHub Pro, Team, or Enterprise, or a public repository.

## Quickstart

```bash
mise install
task setup
task dev
```

Then open: <http://127.0.0.1:8080>

## Development tasks

Run a full local quality gate:

```bash
task check
```

`task test:unit` runs the race tests. `task test:fuzz` runs `FuzzClean` for 20 seconds. `task check` does not run that fuzzer.

See `docs/development/setup.md` and `docs/development/tasks.md` for details.
