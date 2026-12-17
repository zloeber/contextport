---
name: use-contextport
description: >-
  Reads a ContextPort publication URL as short-lived, read-only context from a
  private git repository. Use when the user shares a /s/ link, a contextport
  guest URL, or asks to pull that published context into ChatGPT, Claude, or
  another chat.
---

# Use a ContextPort publication

The user wanted select remote context of complex private git projects brought into chats with online AI providers via a simple URL for a short period of time. A publication URL is that URL. It is not a GitHub credential.

## Fetch

1. Keep the capability inside the URL. Do not commit it, write it into the repository, or repeat it in logs.
2. Normalize the base to `https://host/s/{capability}`. Drop a trailing slash and drop anything from `/api` onward. The HTML at `{base}/` is a reading guide with these same three calls and a map of the tree. `{base}/browse` is the file browser for a person. Read the repository with the three API calls.
3. `GET {base}/api/tree`. Response: `{"entries":[{"path","type","size"}]}`. `type` is `blob` or `tree`.
4. `GET {base}/api/blob?path={url-encoded path}`. Response: `path`, `size`, `binary`, `too_large`, and `content` when the file is text under the display cap.
5. `GET {base}/api/commits` only when history matters. Response: `{"commits":[{"sha","message","author","date"}]}`.

A missing, expired, or revoked capability is HTTP 404. Stop. Do not ask for a GitHub token and do not retry against `api.github.com`. A 404 on `/api/blob` with a working tree means that path was filtered or is not in the tree.

## Read

- List the tree, then fetch the files the user named. Skip entries with `binary` or `too_large` set; `content` is omitted for those.
- The server already applied path rules. Do not try to read `.env`, keys, or other paths that are absent.
- The view is the live filtered branch, not a snapshot. Say which path each excerpt came from.
- The link keeps working until it expires or the operator revokes it. It is not burn-after-read.
