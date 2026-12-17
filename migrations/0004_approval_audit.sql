ALTER TABLE changesets ADD COLUMN approval_digest TEXT;

ALTER TABLE audit_events ADD COLUMN workspace_id TEXT NOT NULL DEFAULT '';
