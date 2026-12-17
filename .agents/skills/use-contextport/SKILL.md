---
name: use-contextport
description: >-
  Reads a ContextPort publication as short-lived context from a local Git
  working tree. Use when the user shares a /s/ link, a contextport guest URL,
  or a bearer capability and asks to pull that published context into ChatGPT,
  Claude, or another chat.
---

# Use a ContextPort publication

The user wanted select context from a local Git working tree brought into chats with online AI providers. A capability is the secret for that access. It is not a GitHub credential.

## Fetch

1. Keep the capability secret. Do not commit it, write it into the repository, or repeat it in logs.
2. Call the read API with `Authorization: Bearer` and the raw capability. The base is `https://host/api/v1`. Do not put the capability in the URL.
3. `GET /api/v1/tree`. Response: `{"entries":[{"path","type","size","sha256"}]}`. `type` is `file` or `dir`.
4. `GET /api/v1/blob?path={url-encoded path}`. Response: `path`, `size`, `sha256`, and `content` when the file is text the policy allows.
5. `GET /api/v1/workspace` describes the workspace name, branch, head, and policy. `GET /api/v1/search` and `GET /api/v1/status` are available on the same bearer.

A missing, expired, or revoked capability is HTTP 404. Stop. Do not ask for a GitHub token and do not retry against `api.github.com`. A 404 on `/api/v1/blob` with a working tree means that path was filtered or is not in the tree.

`/s/{capability}/` and `/s/{capability}/browse` are a read-only browser for a person. They answer only a `read` capability. A `propose` or `apply` capability on those URLs is 404. Use the bearer `/api/v1` routes instead.

## Read

- List the tree, then fetch the files the user named.
- The server already applied path rules. Do not try to read `.env`, keys, or other paths that are absent.
- The view is the live local working tree, not a snapshot. Say which path each excerpt came from.
- The capability keeps working until it expires or the operator revokes it. It is not burn-after-read.
