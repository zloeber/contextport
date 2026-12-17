# ContextPort

ContextPort is a self-hosted knowledge publishing and access gateway for private repositories. It provides:

- A browser-first operator dashboard.
- A separate external HTTP interface for published content.
- Security-first publication controls and capability-based access (planned in phased delivery).

## Problem Statement

I wanted select remote context of complex private git projects to be brought into chats with online AI providers via a simple URL for a short period of time.

## Usage

A publication lasts 1 hour, 8 hours, 24 hours, or 7 days, and the operator can revoke it immediately. After expiry or revocation the link behaves as if it does not exist. The secret is shown to the operator once and stored only as a SHA-256 hash. Anyone who has the URL can keep reading until that deadline. There is no burn-after-read and no request limit.

```mermaid
sequenceDiagram
    participant Operator
    participant ContextPort
    participant Workspace as Local Git directory
    participant Guest as Guest or AI harness

    Operator->>ContextPort: Point at a local directory
    ContextPort->>Workspace: Read the working tree
    ContextPort->>ContextPort: Filter paths and scan
    Operator->>ContextPort: Mint link (1h, 8h, 24h, or 7d)
    ContextPort-->>Operator: Show raw capability once
    Guest->>ContextPort: GET /api/v1/tree or /api/v1/blob with Authorization Bearer
    ContextPort->>Workspace: Re-read the working tree
    ContextPort-->>Guest: Filtered files only
    Note over ContextPort,Guest: Expiry or revoke makes the same capability fail
```

The operator points ContextPort at a local Git directory. A guest, including ChatGPT or Claude, calls `/api/v1` with `Authorization: Bearer` and the raw capability. `GET /api/v1/workspace`, `/tree`, `/blob`, `/search`, and `/status` accept `read`, `propose`, and `apply`. The HTML page at `/s/{capability}/` is a reading guide, and `/s/{capability}/browse` is the file browser. Those two URLs work only for a `read` capability.

## Current status

The operator registers a local directory and creates a revocable link. Guests open `/s/{capability}/` for a reading guide and `/s/{capability}/browse` for the file browser. Agents use `Authorization: Bearer` on `/api/v1`. Path filtering and secret scanning are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See `docs/decisions/0003-reuse-gh-relay.md`.

Try the built-in handbook:

```bash
task dev:demo
```

`task dev:demo` sets `CONTEXTPORT_DEMO=1`. That creates a temporary Git working tree, commits the handbook, and registers that directory. Then open <http://127.0.0.1:8080>.

For a real tree, set `CONTEXTPORT_WORKSPACE` to the local directory and leave demo mode off. A non-loopback bind, including the container image, also requires `CONTEXTPORT_OPERATOR_TOKEN`.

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

See `docs/development/setup.md` and `docs/development/tasks.md` for details.
