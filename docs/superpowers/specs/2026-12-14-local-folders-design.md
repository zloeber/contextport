# Local folder sources

- Status: Future effort. Paused after architecture approval.
- Date: 2026-12-14
- Sequence: Resume only after the Cloudflare tunnel integration is on `main`. This document does not specify tunnels.

## Problem

An operator can publish a GitHub repository addressed as `owner/name`. The same server should also publish a folder on the machine that runs ContextPort. That folder may be a plain directory or a local git checkout.

## Requirements

These choices are settled:

- Publish both kinds of folder. A directory that contains `.git` is a checkout. Any other directory is a plain folder.
- Guests see the working tree, including uncommitted and untracked files. A checkout also exposes commit history. A plain folder exposes an empty commit list.
- The operator may enter any path. Guest reads stay inside that folder: a `..` segment is rejected, and a symlink that resolves outside the folder is omitted. Directory symlinks are not followed.
- The operator allow and deny lists still apply, and the secret scan still gates creation of the link.
- Reads are live. Each guest request sees the folder as it is at that moment. The scan is not repeated on later reads.
- On a checkout, gitignored paths are omitted, using `.gitignore` and `.git/info/exclude`. The operator's global gitignore is not consulted. `.git` is never listed. Submodules are not entered. A plain folder has no gitignore, so allow and deny are the only filters beyond containment.
- GitHub publications stay available in the same process. `CONTEXTPORT_DEMO` still serves only the built-in handbook and does not offer local folders.

## Approach

Use a per-repository router. The process keeps the GitHub client and gains a local reader. Plain folders are a filesystem walk. A checkout uses `github.com/go-git/go-git/v5` for ignore rules and for the commit list from `HEAD`. File bytes still come from the working tree.

This keeps one static binary and the current distroless image. `CGO_ENABLED=0` stays.

Two alternatives were set aside:

- Calling the `git` binary matches local git more closely and cannot run in the distroless image.
- A process-wide local mode, like demo mode, cannot publish a GitHub repository and a local folder from the same server.

`go-git` is a dependency of the later implementation. This record does not add it.

## Architecture

Approved on 2026-12-14.

A running server keeps both readers. Each saved repository points at one of them.

**Repository record.** A row gains a source, `github` or `local`, and an absolute `local_path`. GitHub rows stay unique on owner, name, and branch. Local rows are unique on the absolute path. The stored path is the cleaned, symlink-resolved directory. Existing database files gain the new columns on startup, and current rows are `github`.

**Router.** `publish.Service` calls the GitHub client or a new `internal/local` reader based on the row. Guest routes stay `GET /s/{token}/api/tree`, `/api/blob`, and `/api/commits`. Allow and deny still run in `internal/filter` before a path is exposed.

**Local reader.** It lists and reads the working tree from disk. A checkout uses `go-git` to decide which paths are ignored and to build the commit list. File bytes come from disk, so uncommitted and untracked files are included.

**Containment.** Every local read is resolved and must stay under the stored root.

**Dashboard.** The add form gains a source choice. GitHub keeps owner/name and branch. Local asks for an absolute path. Allow and deny stay on both. A checkout shows its current branch as a label. A plain folder has none. The label is display only. Published files follow the working tree.

## Resume here

Do not implement from this document yet. After the Cloudflare tunnel integration has landed, continue the design in this order:

1. Data flow for add, scan, publish, and guest tree, blob, and commits, including how a live local read fits the current blob-by-SHA path.
2. Error handling for a missing path, a file, a path outside the resolved root, an unreadable directory, and a checkout `go-git` cannot open.
3. Tests for containment, gitignore, plain folders, dirty checkouts, and a GitHub row living beside a local row.

The tunnel change should leave publication sources as they are: GitHub, or the demo handbook.
