ALTER TABLE capabilities ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE capabilities ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE capabilities ADD COLUMN permissions TEXT NOT NULL DEFAULT '';
ALTER TABLE capabilities ADD COLUMN path_prefixes TEXT NOT NULL DEFAULT '';
ALTER TABLE capabilities ADD COLUMN inspect_all INTEGER NOT NULL DEFAULT 0;
ALTER TABLE capabilities ADD COLUMN last_used_at TEXT;

ALTER TABLE changesets ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN agent_id TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN client_type TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN task_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN payload_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN base_revision TEXT NOT NULL DEFAULT '';
ALTER TABLE changesets ADD COLUMN kind TEXT NOT NULL DEFAULT 'changeset';
ALTER TABLE changesets ADD COLUMN sealed INTEGER NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX IF NOT EXISTS idx_changesets_idempotency
ON changesets (workspace_id, capability_id, idempotency_key)
WHERE idempotency_key <> '';
