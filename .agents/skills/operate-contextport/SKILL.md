---
name: operate-contextport
description: >-
  Installs the ContextPort release binary and runs it so the user can publish
  selected files from a local Git directory as a short-lived capability. Use
  when the user asks to install ContextPort, start the gateway, or create a
  publication link for an online AI chat.
---

# Install and run ContextPort

The user wanted select context from a local Git working tree brought into chats with online AI providers. ContextPort is the local gateway that mints that capability. The files stay on this machine. GitHub is not a content source.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/zloeber/contextport/main/install.sh | sh
```

That downloads `contextport-{linux|darwin}-{amd64|arm64}` from the latest GitHub release, checks `SHA256SUMS`, and installs `contextport` to `/usr/local/bin` or `~/.local/bin`. Override the directory with `CONTEXTPORT_INSTALL_DIR`. GitHub Actions, release binaries, and GitHub Pages distribute the binary. They do not supply repository content.

## Run

1. Point ContextPort at a local Git directory with `CONTEXTPORT_WORKSPACE=/absolute/path/to/repo`. There is no GitHub token setting. The process reads that working tree. It does not call GitHub.
2. `contextport` listens on `127.0.0.1:8080` by default. An online AI cannot open loopback. To hand a capability to ChatGPT or Claude, bind a reachable address and set `CONTEXTPORT_OPERATOR_TOKEN`.
3. Open `/`, confirm the directory is registered, then mint a capability. The default scope is `read`. `read` and `propose` last 1 hour, 8 hours, 24 hours, or 7 days. `apply` defaults to 1 hour and maxes at 24 hours. Copy the capability when it is shown. It is not shown again. Revoke it from the dashboard when the chat is done.
4. `CONTEXTPORT_DEMO=1 contextport` creates a temporary Git working tree with the built-in handbook, commits those files, and registers that directory. Use that only to learn the guest API.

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

For a chat that can only open links, copy the `/s/{token}/` URL. A `read` URL is the reading guide. A `propose` or `apply` URL lists the files as HTML links and tells the chat to reply with `CONTEXTPORT-FILE` blocks. Paste that reply into Stage a chat reply. The chat cannot call the API. `/browse` stays read-only. An agent that can set a header can still use `Authorization: Bearer` on `/api/v1`. `/api/commits` is gone.

`propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. The request body limit is 4 MiB (`CONTEXTPORT_MAX_REQUEST_BYTES` / `MaxRequestBytes`). The remote agent never receives Git credentials or a Git write command.

The chat that should read the files uses the `use-contextport` skill.
