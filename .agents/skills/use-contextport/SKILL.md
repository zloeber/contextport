---
name: use-contextport
description: >-
  Reads a ContextPort publication as short-lived context from a local Git
  working tree. Use when the user shares a /s/ link, a contextport guest URL,
  or a bearer capability and asks to pull that published context into ChatGPT,
  Claude, or another chat, or to submit a structured proposal.
---

# Use a ContextPort publication

The user wanted select context from a local Git working tree brought into chats with online AI providers. A capability is the secret for that access. It is not a Git credential, and there is no GitHub token to ask for.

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

## Fetch

1. Keep the capability secret. Do not commit it, write it into the repository, or repeat it in logs.
2. Call `/api/v1` with `Authorization: Bearer` and the raw capability. The base is `https://host/api/v1`. Do not put the capability in the URL.
3. `GET /api/v1/tree`. Response: `{"entries":[{"path","type","size","sha256"}]}`. `type` is `file` or `dir`.
4. `GET /api/v1/blob?path={url-encoded path}`. Response: `path`, `size`, `sha256`, and `content` when the file is text the policy allows.
5. `GET /api/v1/workspace` describes the workspace name, branch, head, and policy. `GET /api/v1/search` and `GET /api/v1/status` are available on the same bearer.
6. `propose` and `apply` use the same bearer. Prefer one proposal for a whole change:

```http
POST /api/v1/proposals
Authorization: Bearer <capability>
Content-Type: application/json

{"title":"Update the docs","files":[{"path":"README.md","operation":"replace","base_sha256":"<sha256 from blob>","content":"# ContextPort\n"}]}
```

`base_sha256` is the SHA-256 of the current file bytes, not a Git blob id. Creation does not write the workspace. `GET /api/v1/proposals/{id}` inspects it. `POST /api/v1/proposals/{id}/validate` rechecks it. `POST /api/v1/proposals/{id}/apply` writes only when this capability is allowed to apply and the hashes still match. A `propose` capability waits for the operator to approve it on the local dashboard. The same routes exist under `/s/{token}/api/v1/` when the token is already in the path. Do not copy the token into a log, a proposal body, or a second URL.

The older one-file change set remains: `POST /api/v1/changesets`, `PUT /api/v1/changesets/{id}/files`, `POST /api/v1/changesets/{id}/validate`, `GET /api/v1/changesets/{id}/diff`, and `POST /api/v1/changesets/{id}/apply`.

A missing, expired, or revoked capability is HTTP 404. A change set that belongs to another workspace is HTTP 404. Stop. Do not ask for a GitHub token, do not retry against `api.github.com`, and do not ask for Git credentials. A 404 on `/api/v1/blob` with a working capability means that path was filtered or is not in this workspace.

A `read` link is `/s/{token}/`. Its browser still uses `/s/{token}/api/tree` and `/api/blob`. A `propose` or `apply` link is also `/s/{token}/`. A chat that can only browse should open that page and the HTML file links on it, then reply with the `CONTEXTPORT-FILE` blocks the page shows. It cannot create the change set. The operator pastes that reply into ContextPort. Do not use code execution and do not call `/api/` from that chat. `/browse` is read-only. `/api/commits` is gone. Agents that can set a header may still use `Authorization: Bearer` on `/api/v1`.

## Read

- List the tree, then fetch the files the user named.
- The server already applied path rules. Do not try to read `.env`, keys, or other paths that are absent.
- The view is the live local working tree, not a snapshot. Say which path each excerpt came from.
- The capability keeps working until it expires or the operator revokes it. It is not burn-after-read.
- The default scope is `read`. `propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval. `apply` defaults to 1 hour and maxes at 24 hours.
- The request body limit is 4 MiB (`CONTEXTPORT_MAX_REQUEST_BYTES` / `MaxRequestBytes`). The remote agent never receives Git credentials or a Git write command.
