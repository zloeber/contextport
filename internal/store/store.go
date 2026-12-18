package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("repository already exists")
	ErrApprovalMismatch = errors.New("approval does not match the staged files")
)

type AuditEvent struct {
	ID            int64
	WorkspaceID   string
	PublicationID string
	Action        string
	Path          string
	RemoteAddr    string
	CreatedAt     time.Time
	TokenPrefix   string
}

type Workspace struct {
	ID             string
	Name           string
	RootPath       string
	HonorGitignore bool
	MaxFileBytes   int64
	Allow          string
	Deny           string
	CreatedAt      time.Time
}

type Capability struct {
	ID           string
	WorkspaceID  string
	TokenHash    string
	TokenPrefix  string
	Scope        string
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	CreatedAt    time.Time
	DisplayName  string
	Description  string
	Permissions  string
	PathPrefixes string
	InspectAll   bool
	LastUsedAt   *time.Time
}

func (c Capability) Status(now time.Time) string {
	if c.RevokedAt != nil {
		return "revoked"
	}
	if !c.ExpiresAt.After(now) {
		return "expired"
	}
	return "active"
}

type Changeset struct {
	ID             string
	WorkspaceID    string
	CapabilityID   string
	Status         string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	ValidatedAt    *time.Time
	ApprovedAt     *time.Time
	AppliedAt      *time.Time
	Error          string
	ApprovalDigest string
	Title          string
	Description    string
	AgentID        string
	ClientType     string
	TaskRef        string
	IdempotencyKey string
	PayloadSHA256  string
	BaseRevision   string
	Kind           string
	Sealed         bool
}

// ProposalMeta is the immutable description stored with a proposal change set.
type ProposalMeta struct {
	Title          string
	Description    string
	AgentID        string
	ClientType     string
	TaskRef        string
	IdempotencyKey string
	PayloadSHA256  string
	BaseRevision   string
}

const capabilityColumns = "id, workspace_id, token_hash, token_prefix, scope, expires_at, revoked_at, created_at, display_name, description, permissions, path_prefixes, inspect_all, last_used_at"

const changesetColumns = "id, workspace_id, capability_id, status, created_at, expires_at, validated_at, approved_at, applied_at, error, approval_digest, title, description, agent_id, client_type, task_ref, idempotency_key, payload_sha256, base_revision, kind, sealed"

type ChangesetFile struct {
	ChangesetID  string
	Path         string
	Operation    string
	BaseSHA256   string
	StagedSHA256 string
	SizeBytes    int64
	ResultSHA256 string
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) AddAudit(ctx context.Context, workspaceID, publicationID, action, path, remote string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_events (workspace_id, publication_id, action, path, remote_addr, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, workspaceID, publicationID, action, path, remote, formatTime(at.UTC()))
	return err
}

func (s *Store) ListAudit(ctx context.Context, limit int) ([]AuditEvent, error) {
	if limit <= 0 {
		limit = 12
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.workspace_id, a.publication_id, a.action, a.path, a.remote_addr, a.created_at, COALESCE(c.token_prefix, '')
		FROM audit_events a
		LEFT JOIN capabilities c ON c.id = a.publication_id
		ORDER BY a.id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEvent
	for rows.Next() {
		var event AuditEvent
		var created string
		if err := rows.Scan(&event.ID, &event.WorkspaceID, &event.PublicationID, &event.Action, &event.Path, &event.RemoteAddr, &created, &event.TokenPrefix); err != nil {
			return nil, err
		}
		ts, err := parseTime(created)
		if err != nil {
			return nil, err
		}
		event.CreatedAt = ts
		out = append(out, event)
	}
	return out, rows.Err()
}

func (s *Store) CreateWorkspace(ctx context.Context, name, rootPath string, honorGitignore bool, maxFileBytes int64, allow, deny string) (Workspace, error) {
	id, err := newID()
	if err != nil {
		return Workspace{}, err
	}
	now := time.Now().UTC()
	honor := 0
	if honorGitignore {
		honor = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO workspaces (id, name, root_path, honor_gitignore, max_file_bytes, allow_patterns, deny_patterns, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, rootPath, honor, maxFileBytes, allow, deny, formatTime(now))
	if err != nil {
		return Workspace{}, err
	}
	return s.GetWorkspace(ctx, id)
}

func (s *Store) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, root_path, honor_gitignore, max_file_bytes, allow_patterns, deny_patterns, created_at
		FROM workspaces ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Workspace
	for rows.Next() {
		ws, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ws)
	}
	return out, rows.Err()
}

func (s *Store) GetWorkspace(ctx context.Context, id string) (Workspace, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, root_path, honor_gitignore, max_file_bytes, allow_patterns, deny_patterns, created_at
		FROM workspaces WHERE id = ?`, id)
	ws, err := scanWorkspace(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	return ws, err
}

// FindWorkspaceByRoot returns the earliest workspace stored for rootPath.
func (s *Store) FindWorkspaceByRoot(ctx context.Context, rootPath string) (Workspace, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, root_path, honor_gitignore, max_file_bytes, allow_patterns, deny_patterns, created_at
		FROM workspaces WHERE root_path = ? ORDER BY created_at ASC LIMIT 1`, rootPath)
	ws, err := scanWorkspace(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	return ws, err
}

func (s *Store) DeleteWorkspace(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, id)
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

func (s *Store) CreateCapability(ctx context.Context, workspaceID, hash, prefix, scope string, expires, now time.Time) (Capability, error) {
	id, err := newID()
	if err != nil {
		return Capability{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO capabilities (id, workspace_id, token_hash, token_prefix, scope, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, workspaceID, hash, prefix, scope, formatTime(expires.UTC()), formatTime(now.UTC()))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Capability{}, ErrConflict
		}
		return Capability{}, err
	}
	return s.getCapability(ctx, id)
}

func (s *Store) FindCapability(ctx context.Context, hash string, now time.Time) (Capability, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+capabilityColumns+` FROM capabilities WHERE token_hash = ?`, hash)
	capability, err := scanCapability(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Capability{}, ErrNotFound
	}
	if err != nil {
		return Capability{}, err
	}
	if capability.RevokedAt != nil || !capability.ExpiresAt.After(now) {
		return Capability{}, ErrNotFound
	}
	return capability, nil
}

func (s *Store) ListCapabilities(ctx context.Context) ([]Capability, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+capabilityColumns+` FROM capabilities ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Capability
	for rows.Next() {
		capability, err := scanCapability(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, capability)
	}
	return out, rows.Err()
}

func (s *Store) RevokeCapability(ctx context.Context, id string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE capabilities SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, formatTime(at.UTC()), id)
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

func (s *Store) CreateChangeset(ctx context.Context, workspaceID, capabilityID string, expires, now time.Time) (Changeset, error) {
	id, err := newID()
	if err != nil {
		return Changeset{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO changesets (id, workspace_id, capability_id, status, created_at, expires_at)
		VALUES (?, ?, ?, 'open', ?, ?)`,
		id, workspaceID, capabilityID, formatTime(now.UTC()), formatTime(expires.UTC()))
	if err != nil {
		return Changeset{}, err
	}
	return s.GetChangeset(ctx, id, workspaceID)
}

func (s *Store) UpsertChangesetFile(ctx context.Context, changesetID, path, operation, baseSHA256, stagedSHA256 string, sizeBytes int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO changeset_files (changeset_id, path, operation, base_sha256, staged_sha256, size_bytes)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(changeset_id, path) DO UPDATE SET
			operation = excluded.operation,
			base_sha256 = excluded.base_sha256,
			staged_sha256 = excluded.staged_sha256,
			size_bytes = excluded.size_bytes,
			result_sha256 = NULL`,
		changesetID, path, operation, baseSHA256, stagedSHA256, sizeBytes)
	return err
}

func (s *Store) ListChangesetFiles(ctx context.Context, changesetID string) ([]ChangesetFile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT changeset_id, path, operation, base_sha256, staged_sha256, size_bytes, result_sha256
		FROM changeset_files WHERE changeset_id = ? ORDER BY path`, changesetID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ChangesetFile
	for rows.Next() {
		file, err := scanChangesetFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, rows.Err()
}

func (s *Store) ListChangesets(ctx context.Context) ([]Changeset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+changesetColumns+` FROM changesets ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Changeset
	for rows.Next() {
		cs, err := scanChangeset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, cs)
	}
	return out, rows.Err()
}

func (s *Store) GetChangeset(ctx context.Context, id, workspaceID string) (Changeset, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+changesetColumns+` FROM changesets WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	cs, err := scanChangeset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Changeset{}, ErrNotFound
	}
	return cs, err
}

func (s *Store) SetChangesetFileResult(ctx context.Context, changesetID, path, resultSHA256 string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE changeset_files SET result_sha256 = ? WHERE changeset_id = ? AND path = ?`,
		resultSHA256, changesetID, path)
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

func (s *Store) ApproveChangeset(ctx context.Context, id, digest string, at time.Time) (Changeset, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+changesetColumns+` FROM changesets WHERE id = ?`, id)
	cs, err := scanChangeset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Changeset{}, ErrNotFound
	}
	if err != nil {
		return Changeset{}, err
	}
	if !cs.ExpiresAt.After(at) {
		return Changeset{}, ErrNotFound
	}
	if cs.Status == "applied" || cs.AppliedAt != nil {
		return Changeset{}, fmt.Errorf("changeset is already applied")
	}
	files, err := s.ListChangesetFiles(ctx, cs.ID)
	if err != nil {
		return Changeset{}, err
	}
	current := DigestFiles(files)
	if len(digest) != len(current) || subtle.ConstantTimeCompare([]byte(digest), []byte(current)) != 1 {
		return Changeset{}, ErrApprovalMismatch
	}
	if err := s.UpdateChangesetStatus(ctx, cs.ID, cs.WorkspaceID, "approved", "", current, at); err != nil {
		return Changeset{}, err
	}
	return s.GetChangeset(ctx, cs.ID, cs.WorkspaceID)
}

func (s *Store) UpdateChangesetStatus(ctx context.Context, id, workspaceID, status, errText, digest string, at time.Time) error {
	stamp := formatTime(at.UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE changesets
		SET status = ?,
			error = ?,
			validated_at = CASE WHEN ? = 'validated' THEN ? ELSE validated_at END,
			approved_at = CASE WHEN ? = 'approved' THEN ? WHEN ? = 'open' THEN NULL ELSE approved_at END,
			approval_digest = CASE WHEN ? = 'approved' THEN ? WHEN ? = 'open' THEN NULL ELSE approval_digest END,
			applied_at = CASE WHEN ? = 'applied' THEN ? ELSE applied_at END
		WHERE id = ? AND workspace_id = ?`,
		status, errText,
		status, stamp,
		status, stamp, status,
		status, digest, status,
		status, stamp,
		id, workspaceID)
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

func (s *Store) DeleteChangeset(ctx context.Context, id, workspaceID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM changesets WHERE id = ? AND workspace_id = ?`, id, workspaceID)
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

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Store) getCapability(ctx context.Context, id string) (Capability, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+capabilityColumns+` FROM capabilities WHERE id = ?`, id)
	capability, err := scanCapability(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Capability{}, ErrNotFound
	}
	return capability, err
}

func scanWorkspace(row rowScanner) (Workspace, error) {
	var ws Workspace
	var honor int
	var created string
	if err := row.Scan(&ws.ID, &ws.Name, &ws.RootPath, &honor, &ws.MaxFileBytes, &ws.Allow, &ws.Deny, &created); err != nil {
		return Workspace{}, err
	}
	ws.HonorGitignore = honor != 0
	ts, err := parseTime(created)
	if err != nil {
		return Workspace{}, err
	}
	ws.CreatedAt = ts
	return ws, nil
}

func scanCapability(row rowScanner) (Capability, error) {
	var capability Capability
	var expires, created string
	var revoked, lastUsed sql.NullString
	var inspectAll int
	if err := row.Scan(
		&capability.ID, &capability.WorkspaceID, &capability.TokenHash, &capability.TokenPrefix, &capability.Scope,
		&expires, &revoked, &created, &capability.DisplayName, &capability.Description, &capability.Permissions,
		&capability.PathPrefixes, &inspectAll, &lastUsed,
	); err != nil {
		return Capability{}, err
	}
	capability.InspectAll = inspectAll != 0
	var err error
	if capability.ExpiresAt, err = parseTime(expires); err != nil {
		return Capability{}, err
	}
	if capability.CreatedAt, err = parseTime(created); err != nil {
		return Capability{}, err
	}
	if revoked.Valid && revoked.String != "" {
		ts, err := parseTime(revoked.String)
		if err != nil {
			return Capability{}, err
		}
		capability.RevokedAt = &ts
	}
	if lastUsed.Valid && lastUsed.String != "" {
		ts, err := parseTime(lastUsed.String)
		if err != nil {
			return Capability{}, err
		}
		capability.LastUsedAt = &ts
	}
	return capability, nil
}

func scanChangeset(row rowScanner) (Changeset, error) {
	var cs Changeset
	var created, expires string
	var validated, approved, applied sql.NullString
	var digest sql.NullString
	var sealed int
	if err := row.Scan(
		&cs.ID, &cs.WorkspaceID, &cs.CapabilityID, &cs.Status, &created, &expires,
		&validated, &approved, &applied, &cs.Error, &digest,
		&cs.Title, &cs.Description, &cs.AgentID, &cs.ClientType, &cs.TaskRef,
		&cs.IdempotencyKey, &cs.PayloadSHA256, &cs.BaseRevision, &cs.Kind, &sealed,
	); err != nil {
		return Changeset{}, err
	}
	cs.Sealed = sealed != 0
	var err error
	if cs.CreatedAt, err = parseTime(created); err != nil {
		return Changeset{}, err
	}
	if cs.ExpiresAt, err = parseTime(expires); err != nil {
		return Changeset{}, err
	}
	if cs.ValidatedAt, err = parseNullTime(validated); err != nil {
		return Changeset{}, err
	}
	if cs.ApprovedAt, err = parseNullTime(approved); err != nil {
		return Changeset{}, err
	}
	if cs.AppliedAt, err = parseNullTime(applied); err != nil {
		return Changeset{}, err
	}
	if digest.Valid {
		cs.ApprovalDigest = digest.String
	}
	return cs, nil
}

func scanChangesetFile(row rowScanner) (ChangesetFile, error) {
	var file ChangesetFile
	var result sql.NullString
	if err := row.Scan(&file.ChangesetID, &file.Path, &file.Operation, &file.BaseSHA256, &file.StagedSHA256, &file.SizeBytes, &result); err != nil {
		return ChangesetFile{}, err
	}
	if result.Valid {
		file.ResultSHA256 = result.String
	}
	return file, nil
}

func parseNullTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid || value.String == "" {
		return nil, nil
	}
	ts, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &ts, nil
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}
