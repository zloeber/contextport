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
    participant GitHub
    participant Guest as Guest or AI harness

    Operator->>ContextPort: Register private repo and branch
    ContextPort->>GitHub: Read tree with the server token
    ContextPort->>ContextPort: Filter paths, scan, block on high severity
    Operator->>ContextPort: Mint link (1h, 8h, 24h, or 7d)
    ContextPort-->>Operator: Show raw capability once
    Guest->>ContextPort: GET /s/{capability}/api/tree or /api/blob
    ContextPort->>GitHub: Re-read the pinned branch
    ContextPort-->>Guest: Filtered files only
    Note over ContextPort,Guest: Expiry or revoke makes the same URL fail
```

That guest URL is the piece you would hand to ChatGPT or Claude Desktop. The GitHub token never leaves ContextPort. A client that can make HTTPS GET requests can use /s/{capability}/api/tree, /api/blob, and /api/commits. The HTML page at /s/{capability}/ is a reading guide. /s/{capability}/browse is the file browser.

## Current status

The operator dashboard registers a repository, scans it, and creates a revocable read-only link. Guests open `/s/{capability}/` for a reading guide and `/s/{capability}/browse` for the file browser. Path filtering, the GitHub client, and secret scanning are adapted from [gh-relay](https://github.com/soub4i/gh-relay). See `docs/decisions/0003-reuse-gh-relay.md`.

Try it without a GitHub token:

```bash
task dev:demo
```

Then open <http://127.0.0.1:8080> and add `contextport/handbook`.

With a real repository, set `GITHUB_TOKEN` and leave demo mode off. `CONTEXTPORT_GITHUB_TOKEN` overrides it when you want a separate credential. A non-loopback bind, including the container image, also requires `CONTEXTPORT_OPERATOR_TOKEN`.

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
