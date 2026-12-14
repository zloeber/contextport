CREATE TABLE IF NOT EXISTS repositories (
    id TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    name TEXT NOT NULL,
    branch TEXT NOT NULL,
    allow_patterns TEXT NOT NULL DEFAULT '',
    deny_patterns TEXT NOT NULL DEFAULT '',
    scan_json TEXT NOT NULL DEFAULT '[]',
    scanned_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE (owner, name, branch)
);

CREATE TABLE IF NOT EXISTS publications (
    id TEXT PRIMARY KEY,
    repository_id TEXT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    token_prefix TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    publication_id TEXT,
    action TEXT NOT NULL,
    path TEXT NOT NULL DEFAULT '',
    remote_addr TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_publications_repository ON publications(repository_id);
CREATE INDEX IF NOT EXISTS idx_audit_publication ON audit_events(publication_id);
