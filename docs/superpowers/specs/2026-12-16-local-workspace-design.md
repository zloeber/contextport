# Local workspace gateway

- Status: Approved, not yet implemented.
- Date: 2026-12-16

## Problem

ContextPort reads a GitHub repository with a server token and publishes a read-only capability URL. The local machine should own the Git working tree. A remote agent may inspect that tree and propose file replacements. The process enforces the boundary. It is not a remote Git client, a GitHub proxy, or a general-purpose filesystem server.

## Decisions

- The GitHub client, both token settings, and `/s/{token}/api/tree`, `/blob`, and `/commits` leave in the same branch that introduces the local read API. Main does not keep two sources.
- Write capabilities authenticate with `Authorization: Bearer`. A pasted `/s/{token}/` URL stays a read-only browser, and only a `read` capability works on that URL.
- The first change-set contract is full-file `create` and `replace`. Delete and unified-diff apply are out of this work.
- SQLite stores many workspaces. The first running process registers the single directory in `CONTEXTPORT_WORKSPACE`. A remote request cannot add or switch a root.
- `.env.*` includes `.env.example`.
- A high-severity secret finding blocks the read and the staged write.
- GitHub Actions, release binaries, and GitHub Pages stay. They distribute the binary.

## Requirements

- One configured directory is a normal Git working tree or a linked worktree. A bare repository is rejected. `.git` as a directory and `.git` as a `gitdir:` file are both valid on disk and both invisible to the API.
- Registration happens from the environment or the loopback operator dashboard. The guest listener has no registration route.
- The process preserves the current branch, HEAD, index, and uncommitted work. It does not checkout, switch, commit, push, merge, reset, clean, fetch, or pull.
- Every read and every write uses the same path policy.
- A modification names the SHA-256 of the current file bytes. A mismatch is HTTP 409 and writes nothing.
- Apply replaces files in the existing working tree with a temp file and `rename`, then restores backups if a later file fails.
- Default capability scope is `read`. `propose` applies only after a loopback operator approval. `apply` skips that gate and is unselected unless the operator chooses it.
- Capabilities are 32 cryptographically random bytes, stored as SHA-256, revocable, expiring, and bound to one workspace. Logs never contain the raw secret.
- Staged bytes live under the data directory at mode `0700`, outside the repository, and are removed on apply, delete, and expiry.
- SQLite remains the only database. No Redis, PostgreSQL, or Kubernetes.

## Architecture

The process keeps two listeners.

The loopback listener registers workspaces, mints and revokes capabilities, approves change sets, and keeps the existing tunnel start and stop routes. The guest listener serves `GET /static/`, the read-only `/s/{token}/` browser for a `read` capability, and `/api/v1/*` for a bearer capability. Login, dashboard, health, registration, and approval are absent from the guest mux.

Git metadata uses a fixed argv and a cleared execution environment:

- `GIT_CONFIG_NOSYSTEM=1`
- `GIT_CONFIG_GLOBAL` and `GIT_CONFIG_SYSTEM` point at `os.DevNull`
- `GIT_TERMINAL_PROMPT=0`
- `GIT_OPTIONAL_LOCKS=0`
- `GIT_PAGER=cat`
- `git -c core.fsmonitor= -c core.hooksPath=/dev/null -c diff.external= -c core.sshCommand= -c protocol.allow=never`
- commands: `rev-parse --is-inside-work-tree`, `--is-bare-repository`, `--show-toplevel`, `--abbrev-ref HEAD`, `HEAD`, and `status --porcelain=v1 -z --untracked-files=normal`
- `--show-toplevel` must be the configured root after symlink resolution
- no user-controlled arguments

Content hashes are SHA-256 of file bytes. The workspace `head` field is the Git commit SHA. Search is an in-process literal scan, with optional Go `regexp`, a match cap, and a deadline. `git grep` and ripgrep are not used.

## Path policy

Order for every relative path:

1. `Clean` rejects NUL, backslash, `%2e`, `%2f`, `%5c` (any case), a `..` segment, and an absolute path. `.` segments collapse. The result is NFC, slash-separated, and relative.
2. Mandatory deny, case-insensitive, cannot be lifted by gitignore negation, an operator allow rule, or the request.
3. Gitignore, when the workspace honors it. Last matching rule wins. Negation cannot revive a mandatory deny because step 2 already returned.
4. Operator allow/deny globs from `internal/filter`. Deny wins. An empty allow list adds no extra restriction.
5. Symlink walk with `O_NOFOLLOW`. A resolved path must stay inside the root (`filepath.Rel` rejects `..`). A write whose final element is a symlink is rejected. Reads may follow a symlink that stays inside the root.
6. Files over `CONTEXTPORT_MAX_FILE_BYTES` (default 1048576) are rejected. Directories are not size-checked.
7. Binary extensions are rejected for file content. No extension is allowlisted in this work.
8. `internal/secretscan` runs on outgoing and incoming bytes. High severity rejects.

Mandatory deny segments: `.git`, `.ssh`, `.aws`, `.azure`, `.kube`, `.gnupg`, `.password-store`, `.docker`, `secrets`.

Mandatory deny basenames: `.env`, `.env.*`, `.npmrc`, `.pypirc`, `.netrc`, `.gitsecrets.lock`, `credentials`, `credentials.json`, `credentials.yml`, `credentials.yaml`, `kubeconfig`, `terraform.tfvars`, `Secretfile.yml`, `id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`.

Mandatory deny extensions: `.pem`, `.key`, `.p12`, `.pfx`, `.p8`, `.kdbx`.

A denied read is HTTP 404. A write the agent submitted is HTTP 422 with `code` and the relative path. Bodies contain neither file bytes nor an absolute path.

## HTTP API

Guest routes require a live capability. Unknown, expired, and revoked capabilities are 404. The wrong scope is 403. The workspace is the one stored on the capability.

`GET /api/v1/workspace` (`read`) returns `id`, directory base `name`, `branch` (`HEAD` when detached), `head`, `dirty`, `policy` (`honor_gitignore`, `max_file_bytes`, `binary: "deny"`, `rules`), and `capability.scope` plus `expires_at`.

`GET /api/v1/tree` returns `entries` of `path`, `type` (`file` or `dir`), `size`, and `sha256` for files at or under the size cap. The listing is capped at 10000 entries.

`GET /api/v1/blob?path=` returns `path`, `size`, `sha256`, and `content` for UTF-8 text without NUL. Anything else is 404.

`GET /api/v1/search?q=&path=&max=` returns `matches` of `path`, `line`, and `snippet`. `regex=1` selects Go regexp. Default `max` is 50. The scan stops at 2 seconds or 10000 files.

`GET /api/v1/status` returns `branch`, `head`, `dirty`, and porcelain `entries` of `path` and `code`. Denied paths are omitted. Process health stays `GET /api/v1/health` on the operator listener.

`POST /api/v1/changesets` (`propose` or `apply`) accepts `ttl_seconds`. Default life is 24 hours. Maximum is 7 days. Response is `id`, `status: "open"`, `expires_at`.

`PUT /api/v1/changesets/{id}/files` accepts one file: `path`, `operation` (`create` or `replace`), `base_sha256` (required for `replace`), and `content`. `create` requires the path to be absent. `replace` requires the hash of the current bytes, including an empty file. A mismatch is 409 and includes `current_sha256`. Repeating a path replaces the staged copy. Request body limit is 4 MiB.

`POST /api/v1/changesets/{id}/validate` rechecks every staged file and sets `validated`.

`GET /api/v1/changesets/{id}/diff` returns a unified diff computed in process.

`POST /api/v1/changesets/{id}/apply` revalidates under a per-workspace lock. `propose` is 403 until `approved_at` is set. `apply` may apply from `validated`. Success returns the diff and each `result_sha256`. A conflict or policy failure writes nothing. A failure after the first rename restores backups and returns `rolled_back: true` with a status per path. A failed restore returns `status: "inconsistent"`.

`DELETE /api/v1/changesets/{id}` removes the row and the staging directory.

Missing parent directories are created on apply only for the approved relative path, mode `0755`, when every ancestor is inside the root and is not a symlink.

Operator routes stay on the loopback listener and keep session plus CSRF: create and delete a workspace, mint and revoke a capability with an explicit scope, list and approve change sets, and the existing tunnel routes.

## Persistence

`schema_migrations` records applied versions. The next migration creates `workspaces` (`id`, `name`, `root_path`, `honor_gitignore`, `max_file_bytes`, `allow_patterns`, `deny_patterns`, `created_at`), `capabilities` (`id`, `workspace_id`, `token_hash`, `token_prefix`, `scope` of `read|propose|apply`, `expires_at`, `revoked_at`, `created_at`), `changesets`, `changeset_files` (`operation`, `base_sha256`, `staged_sha256`, `size_bytes`, `result_sha256`), and workspace-scoped `audit_events`.

`root_path` is stored for the operator and omitted from guest JSON and logs. The migration drops `repositories` and `publications`. Existing capability links stop resolving.

`apply` scope defaults to a 1 hour TTL and a 24 hour maximum. Other scopes keep 1 hour, 8 hours, 24 hours, and 7 days.

## Packages

Keep `cmd/contextport`, `internal/session`, and `internal/tunnel`.

Adapt `internal/config`, `internal/app`, `internal/server`, `internal/store`, `internal/filter` (drop the `github.Tree` import), `internal/secretscan`, and `web`.

Remove `internal/github` and `internal/publish`.

Add `internal/policy`, `internal/workspace`, and `internal/changeset`.

Demo mode creates a temporary Git working tree that contains the handbook, then registers that directory.

## Tests

Cover registration, worktrees, traversal, encoded paths, symlink escape, mandatory deny, gitignore negation, secret scan on read and write, hash conflicts, change-set lifecycle, multi-file rollback, revocation, expiry, capability isolation, concurrent apply, and guest-mux isolation. `FuzzClean` ships with a seed corpus that `go test` runs. `task test:fuzz` runs `-fuzztime=20s`. `task check` does not run the fuzzer.

## Documentation

Rewrite the README, the Pages source, both agent skills, `.pattern/ROUTER.md`, the architecture context, and the threat model in the cutover task. Add ADR 0007. ADR 0006 stays. ADR 0007 supersedes the GitHub-source parts of ADR 0003 and ADR 0004.
