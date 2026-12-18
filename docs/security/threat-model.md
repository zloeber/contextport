# Threat Model

## Assets

- The local Git working tree ContextPort is pointed at.
- Capability secrets, stored only as SHA-256 hashes.
- Staged change-set bytes under the data directory, outside the repository.
- The operator session and loopback approval of a `propose` change set.
- Git metadata. The process reads it with a fixed command list. The remote agent does not receive Git credentials.

## Primary threats

1. A guest listener that also serves the operator dashboard, login, health, registration, or approval.
2. A capability for one workspace reading or applying another workspace's files or change set, or one endpoint reading another endpoint's token or changing its permissions.
3. Secret leakage through source files, change-set bodies, or logs.
4. Path traversal and symlink escape out of the working tree.
5. Request bodies over the 4 MiB limit (`CONTEXTPORT_MAX_REQUEST_BYTES` / `MaxRequestBytes`).
6. Cross-site request forgery on operator mutations, including change-set approval.
7. A remote agent receiving a Git credential or a Git write command.

## Mitigations

- Two listeners. The guest mux serves `/static/`, `/s/{token}/` for a `read`, `propose`, or `apply` capability, and bearer `/api/v1`. `/browse` is `read` only. `/`, `/login`, `/healthz`, `/readyz`, `/repos`, `/workspaces`, and `/changesets/{id}/approve` stay on the loopback operator listener.
- A capability is bound to one workspace. A change set created under another workspace is HTTP 404. The response does not include that workspace's files.
- Default scope is `read`. `propose` applies only after a loopback operator approval. `apply` can apply a validated change set without that approval, defaults to 1 hour, and maxes at 24 hours. A new endpoint defaults to `read`. `POST /api/v1/proposals` stores a sealed proposal and does not write the work tree. `GET` does not mutate. One endpoint cannot update another endpoint.
- Path policy runs on every read and write: clean, mandatory deny, gitignore, operator globs, symlink containment, size, binary rejection, and secret scan. A high-severity finding blocks the read and the staged write.
- The HTML browser uses `/s/{token}/api/tree` and `/api/blob` for `read`. A `propose` or `apply` page lists `/s/{token}/api/v1` URLs so a chat can call them without an Authorization header. The path is redacted in logs. `/browse` stays `read` only. `/api/commits` is not registered.
- Capabilities are 32 cryptographically random bytes, shown once, revocable, and expiring. Logs do not include the raw secret, the operator token, or an absolute workspace path.
- Security headers on all HTTP responses. Request body size limiting. JSON `log/slog` only.
- Loopback is the default bind. Any other bind, including the container image, requires `CONTEXTPORT_OPERATOR_TOKEN`. Operator forms use a session cookie and a CSRF token.
- Git runs as `rev-parse` and `status` with a cleared environment, no user-controlled arguments, and no write subcommand. There is no GitHub token setting. Apply uses a temp file and `rename` in the working tree.

## Still out of scope

- Snapshots and burn-after-read.
- Dashboard authentication beyond a single operator token.
- Delete and unified-diff apply.
