CREATE TABLE IF NOT EXISTS workspaces (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    root_path TEXT NOT NULL,
    honor_gitignore INTEGER NOT NULL DEFAULT 1,
    max_file_bytes INTEGER NOT NULL,
    allow_patterns TEXT NOT NULL DEFAULT '',
    deny_patterns TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS capabilities (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    token_prefix TEXT NOT NULL,
    scope TEXT NOT NULL CHECK (scope IN ('read','propose','apply')),
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS changesets (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id TEXT NOT NULL,
    status TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    validated_at TEXT,
    approved_at TEXT,
    applied_at TEXT,
    error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS changeset_files (
    changeset_id TEXT NOT NULL REFERENCES changesets(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    operation TEXT NOT NULL CHECK (operation IN ('create','replace')),
    base_sha256 TEXT NOT NULL DEFAULT '',
    staged_sha256 TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    result_sha256 TEXT,
    PRIMARY KEY (changeset_id, path)
);

CREATE INDEX IF NOT EXISTS idx_capabilities_workspace ON capabilities(workspace_id);
CREATE INDEX IF NOT EXISTS idx_changesets_workspace ON changesets(workspace_id);
