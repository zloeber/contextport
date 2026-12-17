package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/secretscan"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("repository already exists")
)

type Repository struct {
	ID        string
	Owner     string
	Name      string
	Branch    string
	Allow     string
	Deny      string
	Findings  []secretscan.Finding
	ScannedAt *time.Time
	CreatedAt time.Time
}

type Publication struct {
	ID           string
	RepositoryID string
	TokenHash    string
	TokenPrefix  string
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	CreatedAt    time.Time
	Owner        string
	Name         string
	Branch       string
}

func (p Publication) Status(now time.Time) string {
	if p.RevokedAt != nil {
		return "revoked"
	}
	if !p.ExpiresAt.After(now) {
		return "expired"
	}
	return "active"
}

type AuditEvent struct {
	ID            int64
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
	ID          string
	WorkspaceID string
	TokenHash   string
	TokenPrefix string
	Scope       string
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

type Changeset struct {
	ID           string
	WorkspaceID  string
	CapabilityID string
	Status       string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	ValidatedAt  *time.Time
	ApprovedAt   *time.Time
	AppliedAt    *time.Time
	Error        string
}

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

func (s *Store) CreateRepository(ctx context.Context, owner, name, branch, allow, deny string) (Repository, error) {
	id, err := newID()
	if err != nil {
		return Repository{}, err
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO repositories (id, owner, name, branch, allow_patterns, deny_patterns, scan_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, '[]', ?)`,
		id, owner, name, branch, allow, deny, formatTime(now))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Repository{}, ErrConflict
		}
		return Repository{}, err
	}
	return s.GetRepository(ctx, id)
}

func (s *Store) ListRepositories(ctx context.Context) ([]Repository, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner, name, branch, allow_patterns, deny_patterns, scan_json, scanned_at, created_at
		FROM repositories ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Repository
	for rows.Next() {
		repo, err := scanRepository(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, repo)
	}
	return out, rows.Err()
}

func (s *Store) GetRepository(ctx context.Context, id string) (Repository, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, owner, name, branch, allow_patterns, deny_patterns, scan_json, scanned_at, created_at
		FROM repositories WHERE id = ?`, id)
	repo, err := scanRepository(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Repository{}, ErrNotFound
	}
	return repo, err
}

func (s *Store) SaveScan(ctx context.Context, id string, findings []secretscan.Finding, at time.Time) error {
	if findings == nil {
		findings = []secretscan.Finding{}
	}
	payload, err := json.Marshal(findings)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE repositories SET scan_json = ?, scanned_at = ? WHERE id = ?`, string(payload), formatTime(at.UTC()), id)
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

func (s *Store) DeleteRepository(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM repositories WHERE id = ?`, id)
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

func (s *Store) CreatePublication(ctx context.Context, repositoryID, tokenHash, tokenPrefix string, expires, now time.Time) (Publication, error) {
	id, err := newID()
	if err != nil {
		return Publication{}, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO publications (id, repository_id, token_hash, token_prefix, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, repositoryID, tokenHash, tokenPrefix, formatTime(expires.UTC()), formatTime(now.UTC()))
	if err != nil {
		return Publication{}, err
	}
	return s.getPublication(ctx, `p.id = ?`, id)
}

func (s *Store) ListPublications(ctx context.Context) ([]Publication, error) {
	rows, err := s.db.QueryContext(ctx, publicationSelect()+` ORDER BY p.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Publication
	for rows.Next() {
		pub, err := scanPublication(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, pub)
	}
	return out, rows.Err()
}

func (s *Store) FindPublication(ctx context.Context, tokenHash string) (Publication, error) {
	return s.getPublication(ctx, `p.token_hash = ?`, tokenHash)
}

func (s *Store) RevokePublication(ctx context.Context, id string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE publications SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, formatTime(at.UTC()), id)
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

func (s *Store) AddAudit(ctx context.Context, publicationID, action, path, remote string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_events (publication_id, action, path, remote_addr, created_at)
		VALUES (?, ?, ?, ?, ?)`, publicationID, action, path, remote, formatTime(at.UTC()))
	return err
}

func (s *Store) ListAudit(ctx context.Context, limit int) ([]AuditEvent, error) {
	if limit <= 0 {
		limit = 12
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.publication_id, a.action, a.path, a.remote_addr, a.created_at, COALESCE(p.token_prefix, '')
		FROM audit_events a
		LEFT JOIN publications p ON p.id = a.publication_id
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
		if err := rows.Scan(&event.ID, &event.PublicationID, &event.Action, &event.Path, &event.RemoteAddr, &created, &event.TokenPrefix); err != nil {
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
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, token_hash, token_prefix, scope, expires_at, revoked_at, created_at
		FROM capabilities WHERE token_hash = ?`, hash)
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

func (s *Store) GetChangeset(ctx context.Context, id, workspaceID string) (Changeset, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, capability_id, status, created_at, expires_at, validated_at, approved_at, applied_at, error
		FROM changesets WHERE id = ? AND workspace_id = ?`, id, workspaceID)
	cs, err := scanChangeset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Changeset{}, ErrNotFound
	}
	return cs, err
}

func (s *Store) UpdateChangesetStatus(ctx context.Context, id, workspaceID, status, errText string, at time.Time) error {
	stamp := formatTime(at.UTC())
	res, err := s.db.ExecContext(ctx, `
		UPDATE changesets
		SET status = ?,
			error = ?,
			validated_at = CASE WHEN ? = 'validated' THEN ? ELSE validated_at END,
			approved_at = CASE WHEN ? = 'approved' THEN ? ELSE approved_at END,
			applied_at = CASE WHEN ? = 'applied' THEN ? ELSE applied_at END
		WHERE id = ? AND workspace_id = ?`,
		status, errText,
		status, stamp,
		status, stamp,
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

func (s *Store) getPublication(ctx context.Context, where string, arg any) (Publication, error) {
	row := s.db.QueryRowContext(ctx, publicationSelect()+` WHERE `+where, arg)
	pub, err := scanPublication(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Publication{}, ErrNotFound
	}
	return pub, err
}

func publicationSelect() string {
	return `
		SELECT p.id, p.repository_id, p.token_hash, p.token_prefix, p.expires_at, p.revoked_at, p.created_at,
		       r.owner, r.name, r.branch
		FROM publications p
		JOIN repositories r ON r.id = p.repository_id`
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRepository(row rowScanner) (Repository, error) {
	var repo Repository
	var findings string
	var scanned sql.NullString
	var created string
	if err := row.Scan(&repo.ID, &repo.Owner, &repo.Name, &repo.Branch, &repo.Allow, &repo.Deny, &findings, &scanned, &created); err != nil {
		return Repository{}, err
	}
	if err := json.Unmarshal([]byte(findings), &repo.Findings); err != nil {
		return Repository{}, fmt.Errorf("decode scan: %w", err)
	}
	if scanned.Valid && scanned.String != "" {
		ts, err := parseTime(scanned.String)
		if err != nil {
			return Repository{}, err
		}
		repo.ScannedAt = &ts
	}
	ts, err := parseTime(created)
	if err != nil {
		return Repository{}, err
	}
	repo.CreatedAt = ts
	return repo, nil
}

func scanPublication(row rowScanner) (Publication, error) {
	var pub Publication
	var expires, created string
	var revoked sql.NullString
	if err := row.Scan(&pub.ID, &pub.RepositoryID, &pub.TokenHash, &pub.TokenPrefix, &expires, &revoked, &created, &pub.Owner, &pub.Name, &pub.Branch); err != nil {
		return Publication{}, err
	}
	var err error
	if pub.ExpiresAt, err = parseTime(expires); err != nil {
		return Publication{}, err
	}
	if pub.CreatedAt, err = parseTime(created); err != nil {
		return Publication{}, err
	}
	if revoked.Valid && revoked.String != "" {
		ts, err := parseTime(revoked.String)
		if err != nil {
			return Publication{}, err
		}
		pub.RevokedAt = &ts
	}
	return pub, nil
}

func (s *Store) getCapability(ctx context.Context, id string) (Capability, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, token_hash, token_prefix, scope, expires_at, revoked_at, created_at
		FROM capabilities WHERE id = ?`, id)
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
	var revoked sql.NullString
	if err := row.Scan(&capability.ID, &capability.WorkspaceID, &capability.TokenHash, &capability.TokenPrefix, &capability.Scope, &expires, &revoked, &created); err != nil {
		return Capability{}, err
	}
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
	return capability, nil
}

func scanChangeset(row rowScanner) (Changeset, error) {
	var cs Changeset
	var created, expires string
	var validated, approved, applied sql.NullString
	if err := row.Scan(
		&cs.ID, &cs.WorkspaceID, &cs.CapabilityID, &cs.Status, &created, &expires,
		&validated, &approved, &applied, &cs.Error,
	); err != nil {
		return Changeset{}, err
	}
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
