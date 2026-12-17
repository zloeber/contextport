# Local Workspace Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the GitHub read gateway with one local Git working-tree gateway that can read permitted files and apply approved full-file replacements.

**Architecture:** `internal/policy` decides which relative paths exist. `internal/workspace` reads one working tree and locked Git metadata. `internal/changeset` stages and atomically applies full-file creates and replaces. The guest listener serves bearer `/api/v1` plus a read-only browser. The loopback listener keeps operator registration and approval.

**Tech Stack:** Go 1.26, `net/http`, `modernc.org/sqlite`, `golang.org/x/text/unicode/norm`, existing `internal/filter` and `internal/secretscan`.

## Global Constraints

- Spec: `docs/superpowers/specs/2026-12-16-local-workspace-design.md`. Exact values in that file govern.
- One local filesystem source when this branch is ready to merge. Do not keep `internal/github` or a GitHub token setting on the final commit.
- Mandatory deny cannot be overridden by gitignore negation, operator allow rules, or request fields.
- `.env.*` includes `.env.example`.
- Content hash is SHA-256 of file bytes. Git HEAD is a separate field named `head`.
- Apply does not invoke Git. A hash mismatch is HTTP 409 and writes nothing.
- Default scope is `read`. `apply` is off unless the operator selects it.
- Write scopes accept only `Authorization: Bearer`. `/s/{token}/` accepts only `read`.
- Never log raw capabilities, `Authorization`, request bodies, or absolute workspace roots.
- Guest mux does not mount `/`, `/login`, `/healthz`, `/readyz`, `/repos`, or `/workspaces`.
- JSON `log/slog` only. `CGO_ENABLED=0` stays. Quality gate is `task check`.
- Tests use `t.Fatalf`. Table-driven tests are not the house style.
- Do not add Redis, PostgreSQL, Kubernetes, MCP, or a Git write command.
- First change-set operations are `create` and `replace` only.

---

### Task 1: Path policy

**Files:**
- Create: `internal/policy/clean.go`
- Create: `internal/policy/deny.go`
- Create: `internal/policy/gitignore.go`
- Create: `internal/policy/decide.go`
- Create: `internal/policy/clean_test.go`
- Create: `internal/policy/deny_test.go`
- Create: `internal/policy/gitignore_test.go`
- Create: `internal/policy/decide_test.go`
- Modify: `go.mod` and `go.sum` for `golang.org/x/text`

**Interfaces:**
- Consumes: `internal/filter.Policy.AllowPath`
- Produces:
  - `func Clean(raw string) (string, error)`
  - `var ErrPath, ErrMandatory, ErrGitignore, ErrOperator, ErrBinary, ErrOversize error`
  - `func MandatoryDeny(rel string) bool`
  - `func BinaryPath(rel string) bool`
  - `type Rule struct { Base string; Pattern string; Negate bool; DirOnly bool; Anchored bool }`
  - `func ParseGitignore(base, text string) []Rule`
  - `func Ignored(rules []Rule, rel string, isDir bool) bool`
  - `type Input struct { Rel string; IsDir bool; Size int64; Gitignored bool }`
  - `type Options struct { HonorGitignore bool; MaxFileBytes int64; Operator *filter.Policy }`
  - `func Decide(in Input, opt Options) error`

This task does not touch the HTTP server or delete GitHub. `go test ./internal/policy/` must pass, and `go test ./internal/filter/ ./internal/secretscan/` must still pass.

- [ ] **Step 1: Write the failing tests**

`Clean` rejects NUL, `\`, `%2e`, `%2f`, `%5c` in any case, a `..` segment, and an empty result. `foo/./bar` and `foo//bar` become `foo/bar`. `foo/../bar` is `ErrPath` and does not collapse to `bar`.

`MandatoryDeny` is true for `.git`, `.git/config`, `.GIT/HEAD`, `.env`, `.env.example`, `services/api/.env.local`, `.ssh/config`, `.aws/credentials`, `.docker/config.json`, `secrets/a.yml`, `id_ed25519`, `certs/a.pem`, `Secretfile.yml`, and `src/Secretfile.yml`. It is false for `README.md`, `src/main.go`, and `notes/notenv`.

`ParseGitignore` plus `Ignored`: `*.log` ignores `a.log` and `dir/a.log`; `!keep.log` after `*.log` does not ignore `keep.log`; `/root.txt` ignores `root.txt` and not `dir/root.txt`; `build/` ignores directory `build` and `build/out.o` and not file `build.log`; blank lines and `# comments` are skipped.

`Decide` returns `ErrMandatory` for `.env` even when gitignore negation makes `Gitignored` false and even when the operator allow list is `src/**` or empty. `src/main.go` with an empty operator policy returns nil. `image.png` returns `ErrBinary`. A file of size `MaxFileBytes+1` returns `ErrOversize`. A directory is neither binary nor oversize. `ErrGitignore` is returned only when `HonorGitignore` is true and `Gitignored` is true and the path is not mandatory-denied.

`FuzzClean` adds seeds `README.md`, `..`, `../.git/config`, `%2e%2e/secret`, `.env`, `foo/../../etc/passwd`, `foo\\bar`, a string containing NUL, `.git`, and `dir/./file`. The invariant: a successful clean has no `..` segment, no leading slash, no backslash, no NUL, and no `%`.

- [ ] **Step 2: Run the tests and confirm they fail to compile**

Run: `go test ./internal/policy/`

Expected: FAIL because the package is undefined.

- [ ] **Step 3: Implement**

`Clean` trims space, rejects NUL and `\`, rejects `%2e`, `%2f`, and `%5c` case-insensitively, trims leading slashes, normalizes with `norm.NFC`, rejects any `..` segment before `path.Clean`, then rejects `.`, `..`, a `../` prefix, and a leading slash.

`MandatoryDeny` lowercases the cleaned path. Deny the segments and basenames and extensions listed in the spec. `.env` and prefix `.env.` match the base name.

`BinaryPath` uses the extension list in `internal/secretscan` `hasBinaryExtension`: `.7z`, `.a`, `.avi`, `.bin`, `.bmp`, `.bz2`, `.class`, `.dll`, `.dylib`, `.eot`, `.exe`, `.gif`, `.gz`, `.ico`, `.jar`, `.jpeg`, `.jpg`, `.mov`, `.mp3`, `.mp4`, `.o`, `.otf`, `.pdf`, `.png`, `.pyc`, `.pyo`, `.so`, `.tar`, `.ttf`, `.wasm`, `.webp`, `.woff`, `.woff2`, `.xz`, `.zip`.

`ParseGitignore` skips blanks and lines whose first non-space character is `#`. A leading `!` sets `Negate`. A trailing `/` sets `DirOnly` and is stripped. A pattern that contains `/` after that is `Anchored`. `Base` is the directory of that gitignore file, `""` at the root.

`Ignored` walks rules in order. The last match wins. An unanchored pattern matches the relative path from `Base` in any subdirectory. An anchored pattern matches only from `Base`. `**` matches across directories. `*` and `?` do not. A `DirOnly` rule matches the directory and everything under it.

`Decide` requires `Rel` to already be a successful `Clean` result. Order is mandatory, then gitignore, then `Operator.AllowPath` when the policy is enabled, then binary, then size. Directories skip binary and size. `MaxFileBytes <= 0` returns `ErrOversize` for files.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/policy/ ./internal/filter/ ./internal/secretscan/`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/policy go.mod go.sum
git commit -m "$(cat <<'EOF'
feat: add a path policy that mandatory deny cannot lift

EOF
)"
```

---

### Task 2: Root jail and symlinks

**Files:**
- Create: `internal/policy/root.go`
- Create: `internal/policy/root_test.go`

**Interfaces:**
- Consumes: `Clean`
- Produces:
  - `type Root struct`
  - `func Open(dir string) (*Root, error)`
  - `func (r *Root) Path() string` returns the symlink-resolved absolute root. Callers must not put this value in an API response.
  - `func (r *Root) Resolve(rel string, followFinal bool) (string, error)`

- [ ] **Step 1: Write failing tests under `t.TempDir()`**

`Open` rejects a missing directory. `Resolve("ok.txt")` after creating that file returns a path whose `filepath.Rel` from the root does not start with `..`.

`Resolve("../outside")` and `Resolve("nested/../../outside")` return `ErrPath`.

Create `escape` -> a file outside the root. `Resolve("escape", true)` and `Resolve("escape", false)` both return an error.

Create `inside` -> another file inside the root. `Resolve("inside", true)` succeeds. `Resolve("inside", false)` returns an error because the final element is a symlink.

Create `sub/link` -> `../outside`. Resolving `sub/link` fails.

A path that `Clean` rejects never calls `os.Lstat` on a joined escape. Assert with a file outside the temp root that is not opened: the error is `ErrPath`.

- [ ] **Step 2: Run `go test ./internal/policy/ -run Root` and confirm failure**

- [ ] **Step 3: Implement**

`Open` uses `filepath.Abs` and `filepath.EvalSymlinks` and requires a directory.

`Resolve` runs `Clean` first. Walk each element with `os.Lstat`. When an element is a symlink, reject it if it is the final element and `followFinal` is false. Otherwise read the link, resolve it against its parent, and reject when `filepath.Rel` to the root is `..` or has a `..` prefix. Continue the walk from the resolved directory. Do not use a string prefix check. `O_NOFOLLOW` is `unix.O_NOFOLLOW` on the final open used to prove the file stays inside the root for `followFinal == false` when the final element exists. A missing final element is allowed when every existing ancestor stayed inside the root, so a create can name a new file.

- [ ] **Step 4: `go test ./internal/policy/` passes**

- [ ] **Step 5: Commit `feat: jail workspace paths to the resolved root`**

---

### Task 3: Read-only Git metadata

**Files:**
- Create: `internal/workspace/git.go`
- Create: `internal/workspace/git_test.go`

**Interfaces:**
- Produces:
  - `type Meta struct { Branch string; Head string; Dirty bool; Entries []StatusEntry }`
  - `type StatusEntry struct { Path, Code string }`
  - `func Inspect(ctx context.Context, root string) (Meta, error)`

- [ ] **Step 1: Tests with `git init` in `t.TempDir()`**

A normal repo with one commit on `main` or `master` returns that branch, a 40-character `Head`, and `Dirty == false`.

A second uncommitted file makes `Dirty == true` and includes a porcelain code for that relative path.

A linked worktree (`git worktree add`) inspects successfully. Its toplevel is the worktree root.

A bare repo (`git init --bare`) returns an error.

`Inspect` does not change `git status` afterward: a dirty file is still untracked or modified, and `rev-parse HEAD` is unchanged.

The test sets `core.fsmonitor` and a `core.hooksPath` script that would create a marker file. After `Inspect`, the marker file does not exist.

- [ ] **Step 2: Confirm the test fails to compile**

- [ ] **Step 3: Implement the locked argv from the spec**

Use `exec.CommandContext` with `Dir` set to the root. Replace the environment with the locked list plus `PATH` copied from the current process. Reject a bare repository. Compare `filepath.EvalSymlinks` of `--show-toplevel` to `filepath.EvalSymlinks` of `root`. Parse `-z` porcelain records. A detached HEAD reports `Branch: "HEAD"`.

- [ ] **Step 4: `go test ./internal/workspace/` passes**

- [ ] **Step 5: Commit `feat: read workspace git metadata without running hooks`**

---

### Task 4: Workspace reader

**Files:**
- Create: `internal/workspace/read.go`
- Create: `internal/workspace/read_test.go`

**Interfaces:**
- Consumes: `policy.Open`, `policy.Clean`, `policy.Decide`, `policy.ParseGitignore`, `policy.Ignored`, `Inspect`
- Produces:
  - `type Reader struct`
  - `func New(root string, opt policy.Options) (*Reader, error)`
  - `func (r *Reader) Tree(ctx context.Context) ([]Entry, error)` with `Entry{Path, Type, Size int64, SHA256 string}`
  - `func (r *Reader) Blob(ctx context.Context, rel string) (Blob, error)` with `Blob{Path, Size int64, SHA256, Content string}`
  - `func (r *Reader) Search(ctx context.Context, query, under string, regex bool, max int) ([]Match, error)`
  - `func (r *Reader) Status(ctx context.Context) (Meta, error)` filtering denied paths
  - `var ErrNotFound = errors.New("not found")`

- [ ] **Step 1: Tests**

A temp Git repo contains `README.md`, `.env`, `.gitignore` containing `ignored.txt`, `ignored.txt`, and `notes/a.go`. `Tree` includes `README.md` and `notes/a.go`, omits `.env` and `ignored.txt`, and includes a sha256 for `README.md`. `Blob(".env")` and `Blob("../.env")` and `Blob("%2e%2e/secret")` return `ErrNotFound`. `Blob("README.md")` returns the bytes and matching sha256. `Search("package", "", false, 10)` finds `notes/a.go` when that file contains the query. `Status` omits `.env` even when it is untracked.

HonorGitignore false makes `ignored.txt` visible and still hides `.env`.

Tree stops at 10000 entries. Search default max behavior is the caller's `max`. The reader itself caps a walk at 10000 files and returns within a 2 second context.

- [ ] **Step 2: Confirm compile failure**

- [ ] **Step 3: Implement**

Load `.gitignore` files that are themselves not mandatory-denied, from the root down. Hash with `sha256.Sum256`. Reject blob bodies that contain a NUL or are invalid UTF-8 as `ErrNotFound`. Run `secretscan` on blob bytes and return `ErrNotFound` on high severity. Skip binary files in the tree content hash and omit them from blob reads as `ErrNotFound`. Directories are listed when a visible file lives under them.

- [ ] **Step 4: `go test ./internal/workspace/ ./internal/policy/` passes**

- [ ] **Step 5: Commit `feat: read a working tree through the path policy`**

---

### Task 5: SQLite workspace schema

**Files:**
- Create: `migrations/0002_workspace.sql`
- Modify: `internal/store/store.go`
- Modify: `internal/store/schema.sql` only if embed still needs the baseline for empty databases
- Create: `internal/store/migrate.go`
- Test: `internal/store/store_test.go`

**Interfaces:**
- Produces store methods `CreateWorkspace`, `ListWorkspaces`, `GetWorkspace`, `DeleteWorkspace`, `CreateCapability(workspaceID, hash, prefix, scope string, expires, now time.Time)`, `FindCapability(hash string)`, `RevokeCapability`, `CreateChangeset`, `UpsertChangesetFile`, `ListChangesetFiles`, `GetChangeset(id, workspaceID string)`, `UpdateChangesetStatus`, `DeleteChangeset`, `AddAudit`.
- `FindCapability` returns the row only when `revoked_at` is null and `expires_at` is in the future. Expired and revoked are `ErrNotFound`.
- `GetChangeset` includes `workspace_id` in the query.

- [ ] **Step 1: Test that opening a database creates `schema_migrations` and the new tables, and that a second open does not duplicate version 2**

- [ ] **Step 2: Test that `GetChangeset` for workspace B does not return workspace A's row**

- [ ] **Step 3: Apply migrations from `migrations/*.sql` in order inside a transaction, recorded in `schema_migrations`**

`0002_workspace.sql` adds the workspace tables and does not drop `repositories` or `publications`. The server still uses those tables until Task 8, which drops them. New databases must contain both the current tables and the workspace tables. A second open must not insert version 2 again. Do not switch the HTTP server in this task. `go test ./internal/store/ ./internal/server/` must pass.

- [ ] **Step 4: `go test ./internal/store/` passes**

- [ ] **Step 5: Commit `feat: store workspaces, capabilities, and change sets`**

---

### Task 6: Config

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`

**Interfaces:**
- Keep `GitHubToken` and `githubToken()` until Task 8 deletes them. This task must leave `go test ./internal/app/ ./internal/server/` passing.
- Add `Workspace string` from `CONTEXTPORT_WORKSPACE` (default empty).
- Add `MaxFileBytes int64` from `CONTEXTPORT_MAX_FILE_BYTES`, default `1048576`.
- Add `HonorGitignore bool`, default true, from `CONTEXTPORT_HONOR_GITIGNORE`.
- Raise default `MaxRequestBytes` to `4194304`.
- `Validate`: when `Workspace` is set it must be absolute after `filepath.Abs`. An empty workspace is allowed at config time so tests and the operator form can register later. `MaxFileBytes` must be positive.

- [ ] **Step 1: Add tests for the new settings. Leave the existing GitHub token tests in place until Task 8.**

- [ ] **Step 2: Implement and `go test ./internal/config/ ./internal/app/ ./internal/server/`**

- [ ] **Step 3: Commit `feat: configure a local workspace instead of a GitHub token`**

---

### Task 7: Guest read API

**Files:**
- Modify: `internal/server/server.go`
- Create: `internal/server/workspace_api.go`
- Create: `internal/server/workspace_api_test.go`
- Modify: `internal/app/app.go`

**Interfaces:**
- Bearer capability on `GET /api/v1/workspace`, `/tree`, `/blob`, `/search`, `/status`.
- JSON shapes from the spec.
- 404 for a bad capability and for a denied path. 403 when the scope is missing. This task mints capabilities through the store in tests.
- Redact `Authorization` by never logging that header. Extend access-log tests if a bearer request is logged: the log line must not contain the raw token.
- Mount these routes on both the operator mux and the guest mux. Do not remove the old `/s/{token}/api/*` routes in this task if GitHub is still linked. The reader is used when a workspace row exists.

- [ ] **Step 1: httptest a temp Git repo, mint a read capability, GET tree and blob, and assert `.env` is 404**

- [ ] **Step 2: Implement handlers that call `workspace.Reader`**

- [ ] **Step 3: `go test ./internal/server/ -count=1 -run 'Workspace|Guest'` passes**

- [ ] **Step 4: Commit `feat: serve a bearer read API for the local workspace`**

---

### Task 8: Remove the GitHub source

**Files:**
- Delete: `internal/github/`
- Delete: `internal/publish/`
- Modify: `internal/filter/tree.go` to drop `github.Tree` or delete `FilterTree` if unused
- Modify: `internal/config/config.go` and `internal/config/config_test.go` to delete `GitHubToken` and `githubToken()`
- Modify: `internal/app/app.go`, `internal/server/*.go`, `web` templates, README, `.agents/skills/use-contextport/SKILL.md`, `.agents/skills/operate-contextport/SKILL.md`
- Demo: `CONTEXTPORT_DEMO=1` creates a temp Git repo containing the current handbook markdown and sets it as the workspace

- [ ] **Step 1: Delete the GitHub client and the publish service. Move token hashing next to capability creation in the store or a small `internal/capability` helper with the same 32-byte raw URL encoding and SHA-256. Drop `repositories` and `publications` in a new migration once nothing reads them.**

- [ ] **Step 2: Point guest reads at the workspace reader. Remove `/api/commits`. Keep `/s/{token}/` and `/browse` for `read` capabilities only. A `propose` or `apply` token on `/s/` is 404.**

- [ ] **Step 3: Update tests that constructed `publish.Service` or the demo GitHub client so `go test ./...` passes.**

- [ ] **Step 4: Commit `feat: read the local working tree instead of GitHub`**

---

### Task 9: Change-set stage, validate, and diff

**Files:**
- Create: `internal/changeset/stage.go`
- Create: `internal/changeset/stage_test.go`
- Modify: `internal/server/workspace_api.go`

**Interfaces:**
- `POST /api/v1/changesets`, `PUT .../files`, `POST .../validate`, `GET .../diff`, `DELETE .../{id}`
- Scope `read` is 403 on these routes
- Staging directory `{DataDir}/staging/{id}` mode `0700`
- `create` requires absence. `replace` stores `base_sha256` and rejects at validate time when the file hash differs, without writing the workspace
- Validate runs `Clean`, `Decide`, symlink `Resolve` with `followFinal false`, UTF-8, size, and high-severity `ScanContent`
- Diff is an in-process unified diff. No `git diff`

- [ ] **Step 1: Unit test create, replace, hash mismatch on validate, and `.env` rejection**

- [ ] **Step 2: HTTP test with a `propose` capability**

- [ ] **Step 3: Commit `feat: stage change sets without touching the working tree`**

---

### Task 10: Apply, approval, and rollback

**Files:**
- Create: `internal/changeset/apply.go`
- Create: `internal/changeset/apply_test.go`
- Modify: server routes for `POST .../apply`
- Operator approval can be a store method `ApproveChangeset` plus a loopback `POST /changesets/{id}/approve` with the existing session and CSRF

**Interfaces:**
- Per-workspace mutex around revalidate and rename
- `propose` without `approved_at` gets 403
- `apply` scope may apply from `validated`
- Temp file in the destination directory, fsync, rename
- On a later failure, restore backups. Response includes `rolled_back`
- Two files: first succeeds, second hash mismatches, first content is unchanged afterward
- Concurrent apply of two change sets does not interleave renames
- No Git command in this package

- [ ] **Step 1: Failing apply tests, including rollback and 409**

- [ ] **Step 2: Implement**

- [ ] **Step 3: `go test ./internal/changeset/ ./internal/server/ -count=1` passes**

- [ ] **Step 4: Commit `feat: apply approved file replacements atomically`**

---

### Task 11: Operator dashboard

**Files:**
- Modify: `web` templates and `internal/server/operator.go`

- [ ] **Step 1: Replace the owner/repo/branch form with a local directory path, a scope select whose default is `read`, and an approval button for open change sets**

- [ ] **Step 2: CSRF-protect the new posts. The guest handler test still returns 404 for `POST /workspaces`**

- [ ] **Step 3: Commit `feat: register a local workspace from the operator dashboard`**

---

### Task 12: Isolation, fuzz task, and docs

**Files:**
- Modify: `internal/server/tunnel_test.go`
- Modify: `Taskfile.yml` with `test:fuzz` running `go test ./internal/policy/ -fuzz=FuzzClean -fuzztime=20s`
- Modify: README, `.pattern/ROUTER.md`, `.pattern/context/*`, `docs/security/threat-model.md`, `docs/decisions/0007-local-workspace.md`
- ADR 0007 status Accepted. Note that ADR 0003 and ADR 0004 GitHub-source requirements are superseded. ADR 0006 stays.

- [ ] **Step 1: Guest mux test fails the build if `/`, `/login`, `/healthz`, or `/workspaces` is served there**

- [ ] **Step 2: Capability for workspace A cannot `GET` a change set id created under workspace B (404)**

- [ ] **Step 3: Rewrite the README sequence so the operator points at a local directory and the guest uses bearer `/api/v1`. Update both skills the same way.**

- [ ] **Step 4: `task test:unit` passes**

- [ ] **Step 5: Commit `docs: describe the local workspace gateway`**
