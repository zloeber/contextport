---
name: operate-contextport
description: >-
  Installs the ContextPort release binary and runs it so the user can publish
  selected files from a local Git directory as a short-lived capability. Use
  when the user asks to install ContextPort, start the gateway, or create a
  publication link for an online AI chat.
---

# Install and run ContextPort

The user wanted select context from a local Git working tree brought into chats with online AI providers. ContextPort is the local gateway that mints that capability. The files stay on this machine.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/zloeber/contextport/main/install.sh | sh
```

That downloads `contextport-{linux|darwin}-{amd64|arm64}` from the latest GitHub release, checks `SHA256SUMS`, and installs `contextport` to `/usr/local/bin` or `~/.local/bin`. Override the directory with `CONTEXTPORT_INSTALL_DIR`.

## Run

1. Point ContextPort at a local Git directory with `CONTEXTPORT_WORKSPACE=/absolute/path/to/repo`. Do not set a GitHub token. The process reads that working tree. It does not call GitHub.
2. `contextport` listens on `127.0.0.1:8080` by default. An online AI cannot open loopback. To hand a capability to ChatGPT or Claude, bind a reachable address and set `CONTEXTPORT_OPERATOR_TOKEN`.
3. Open `/`, confirm the directory is registered, then create a link for 1h, 8h, 24h, or 7 days. Copy the capability when it is shown. It is not shown again. Revoke it from the dashboard when the chat is done.
4. `CONTEXTPORT_DEMO=1 contextport` creates a temporary Git working tree with the built-in handbook, commits those files, and registers that directory. Use that only to learn the guest API.

Give the guest an `Authorization: Bearer` token for `/api/v1`. `GET /api/v1/tree` and `GET /api/v1/blob?path=` are the read calls. `/s/{capability}/` is a reading guide for a person, and `/browse` is the file browser. Those pages work only for a `read` capability. The chat that should read the files uses the `use-contextport` skill.
