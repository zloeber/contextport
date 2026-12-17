---
name: operate-contextport
description: >-
  Installs the ContextPort release binary and runs it so the user can publish
  selected files from a private git repository as a short-lived URL. Use when
  the user asks to install ContextPort, start the gateway, or create a
  publication link for an online AI chat.
---

# Install and run ContextPort

The user wanted select remote context of complex private git projects brought into chats with online AI providers via a simple URL for a short period of time. ContextPort is the local gateway that mints that URL. The GitHub token stays on this machine.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/zloeber/contextport/main/install.sh | sh
```

That downloads `contextport-{linux|darwin}-{amd64|arm64}` from the latest GitHub release, checks `SHA256SUMS`, and installs `contextport` to `/usr/local/bin` or `~/.local/bin`. Override the directory with `CONTEXTPORT_INSTALL_DIR`.

## Run

1. For a private repository, set `GITHUB_TOKEN` to a token that can read that repo. `CONTEXTPORT_GITHUB_TOKEN` overrides it. Never put the token in the guest URL or in a chat.
2. `contextport` listens on `127.0.0.1:8080` by default. An online AI cannot open loopback. To hand the URL to ChatGPT or Claude, bind a reachable address and set `CONTEXTPORT_OPERATOR_TOKEN`.
3. Open `/`, register `owner/name` and a branch, then create a link for 1h, 8h, 24h, or 7 days. Copy the URL when it is shown. It is not shown again. Revoke it from the dashboard when the chat is done.
4. `CONTEXTPORT_DEMO=1 contextport` serves the built-in handbook and needs no GitHub token. Use that only to learn the guest API.

Give the guest URL to the chat that should read the files. That URL opens a reading guide. The file browser is at the same URL plus `/browse`. That chat uses the `use-contextport` skill. It calls `GET /s/{capability}/api/tree` and `GET /s/{capability}/api/blob?path=`.
