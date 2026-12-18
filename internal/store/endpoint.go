package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// EndpointInput is one named capability. The token hash is stored. The raw token is not.
type EndpointInput struct {
	WorkspaceID  string
	Hash         string
	Prefix       string
	DisplayName  string
	Description  string
	Permissions  string
	Scope        string
	PathPrefixes string
	InspectAll   bool
	Expires      time.Time
	Now          time.Time
}

// Overlap is another sealed proposal that touches the same relative path.
type Overlap struct {
	ProposalID string
	EndpointID string
	Path       string
}

// GetCapability returns a capability even when it is expired or revoked.
func (s *Store) GetCapability(ctx context.Context, id string) (Capability, error) {
	return s.getCapability(ctx, id)
}

// CreateEndpoint inserts a named capability. Scope must already match Permissions.
func (s *Store) CreateEndpoint(ctx context.Context, in EndpointInput) (Capability, error) {
	id, err := newID()
	if err != nil {
		return Capability{}, err
	}
	inspect := 0
	if in.InspectAll {
		inspect = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO capabilities (
			id, workspace_id, token_hash, token_prefix, scope, expires_at, created_at,
			display_name, description, permissions, path_prefixes, inspect_all)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.WorkspaceID, in.Hash, in.Prefix, in.Scope,
		formatTime(in.Expires.UTC()), formatTime(in.Now.UTC()),
		in.DisplayName, in.Description, in.Permissions, in.PathPrefixes, inspect)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Capability{}, ErrConflict
		}
		return Capability{}, err
	}
	return s.getCapability(ctx, id)
}

// UpdateEndpoint changes identity metadata and permissions. It does not change the token.
func (s *Store) UpdateEndpoint(ctx context.Context, id, displayName, description, permissions, scope, prefixes string, inspectAll bool) (Capability, error) {
	inspect := 0
	if inspectAll {
		inspect = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE capabilities
		SET display_name = ?, description = ?, permissions = ?, scope = ?, path_prefixes = ?, inspect_all = ?
		WHERE id = ?`,
		displayName, description, permissions, scope, prefixes, inspect, id)
	if err != nil {
		return Capability{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Capability{}, err
	}
	if n == 0 {
		return Capability{}, ErrNotFound
	}
	return s.getCapability(ctx, id)
}

// RotateCapability replaces the token hash. The previous secret stops working immediately.
// Expired and revoked rows are left unchanged.
func (s *Store) RotateCapability(ctx context.Context, id, hash, prefix string, now time.Time) (Capability, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE capabilities SET token_hash = ?, token_prefix = ?
		WHERE id = ? AND revoked_at IS NULL AND expires_at > ?`,
		hash, prefix, id, formatTime(now.UTC()))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Capability{}, ErrConflict
		}
		return Capability{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Capability{}, err
	}
	if n == 0 {
		return Capability{}, ErrNotFound
	}
	return s.getCapability(ctx, id)
}

// TouchCapability records a successful use. A failure must not block the request.
func (s *Store) TouchCapability(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE capabilities SET last_used_at = ? WHERE id = ?`, formatTime(at.UTC()), id)
	return err
}

// CreateProposal inserts an unsealed proposal change set. Sealing happens after staging.
func (s *Store) CreateProposal(ctx context.Context, workspaceID, capabilityID string, expires, now time.Time, meta ProposalMeta) (Changeset, error) {
	id, err := newID()
	if err != nil {
		return Changeset{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO changesets (
			id, workspace_id, capability_id, status, created_at, expires_at,
			title, description, agent_id, client_type, task_ref, idempotency_key,
			payload_sha256, base_revision, kind, sealed)
		VALUES (?, ?, ?, 'open', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'proposal', 0)`,
		id, workspaceID, capabilityID, formatTime(now.UTC()), formatTime(expires.UTC()),
		meta.Title, meta.Description, meta.AgentID, meta.ClientType, meta.TaskRef,
		meta.IdempotencyKey, meta.PayloadSHA256, meta.BaseRevision)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Changeset{}, ErrConflict
		}
		return Changeset{}, err
	}
	return s.GetChangeset(ctx, id, workspaceID)
}

// SealProposal freezes a proposal so later staging cannot change its bytes.
func (s *Store) SealProposal(ctx context.Context, id, workspaceID string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE changesets SET sealed = 1
		WHERE id = ? AND workspace_id = ? AND kind = 'proposal' AND sealed = 0`, id, workspaceID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindChangesetByIdempotency returns the proposal stored for one endpoint and key.
func (s *Store) FindChangesetByIdempotency(ctx context.Context, workspaceID, capabilityID, key string) (Changeset, error) {
	if strings.TrimSpace(key) == "" {
		return Changeset{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT `+changesetColumns+` FROM changesets WHERE workspace_id = ? AND capability_id = ? AND idempotency_key = ?`, workspaceID, capabilityID, key)
	cs, err := scanChangeset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Changeset{}, ErrNotFound
	}
	return cs, err
}

// FindChangeset loads one change set by its primary key.
func (s *Store) FindChangeset(ctx context.Context, id string) (Changeset, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+changesetColumns+` FROM changesets WHERE id = ?`, id)
	cs, err := scanChangeset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Changeset{}, ErrNotFound
	}
	return cs, err
}

// ListOverlaps returns other unapplied sealed proposals that share a path.
func (s *Store) ListOverlaps(ctx context.Context, workspaceID, changesetID string) ([]Overlap, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.capability_id, f.path
		FROM changesets c
		INNER JOIN changeset_files f ON f.changeset_id = c.id
		INNER JOIN changeset_files mine ON mine.changeset_id = ? AND mine.path = f.path
		WHERE c.workspace_id = ?
		  AND c.id != ?
		  AND c.kind = 'proposal'
		  AND c.sealed = 1
		  AND c.applied_at IS NULL
		  AND c.status IN ('open', 'validated', 'approved')
		ORDER BY c.created_at, f.path`, changesetID, workspaceID, changesetID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Overlap
	for rows.Next() {
		var item Overlap
		if err := rows.Scan(&item.ProposalID, &item.EndpointID, &item.Path); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
