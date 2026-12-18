package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSchemaMatchesMigration(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0001_init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != schema {
		t.Fatal("migrations/0001_init.sql drifted from internal/store/schema.sql")
	}
}

func TestMigrationCreatesWorkspaceSchemaOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contextport.db")
	st := openAt(t, path)
	requireTables(t, st.db,
		"schema_migrations",
		"audit_events",
		"workspaces",
		"capabilities",
		"changesets",
		"changeset_files",
	)
	names := tableNames(t, st.db)
	if names["repositories"] || names["publications"] {
		t.Fatal("GitHub tables still exist after migration")
	}
	assertSchemaMigrationsColumns(t, st.db)
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("versions = %v", versions)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st = openAt(t, path)
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("second open versions = %v", versions)
	}
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 3`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("version 3 rows = %d", count)
	}
	var applied string
	if err := st.db.QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 2`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if _, err := parseTime(applied); err != nil {
		t.Fatalf("applied_at = %q: %v", applied, err)
	}
}

func TestMigrationUpgradesExistingBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contextport.db")
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO repositories (id, owner, name, branch, created_at)
		VALUES ('repo-1', 'contextport', 'handbook', 'main', '2026-12-16T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO publications (id, repository_id, token_hash, token_prefix, expires_at, created_at)
		VALUES ('pub-1', 'repo-1', 'hash-1', 'abcd12', '2026-12-17T00:00:00Z', '2026-12-16T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st := openAt(t, path)
	names := tableNames(t, st.db)
	if names["repositories"] || names["publications"] {
		t.Fatal("upgrade left GitHub tables in place")
	}
	requireTables(t, st.db, "workspaces", "capabilities", "changesets", "changeset_files", "audit_events")
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("versions = %v", versions)
	}
}

func TestMigrationDropsGitHubTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contextport.db")
	st := openAt(t, path)
	names := tableNames(t, st.db)
	if names["repositories"] || names["publications"] {
		t.Fatal("repositories or publications still exist")
	}
	requireTables(t, st.db, "workspaces", "capabilities", "changesets", "changeset_files", "audit_events")
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("versions = %v", versions)
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0003_drop_github.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != migration0003 {
		t.Fatal("migrations/0003_drop_github.sql drifted from the embedded migration")
	}
	body4, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0004_approval_audit.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body4) != migration0004 {
		t.Fatal("migrations/0004_approval_audit.sql drifted from the embedded migration")
	}
	body5, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0005_endpoints.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body5) != migration0005 {
		t.Fatal("migrations/0005_endpoints.sql drifted from the embedded migration")
	}
	sqlText := strings.ToLower(string(body))
	pub := strings.Index(sqlText, "drop table if exists publications")
	repo := strings.Index(sqlText, "drop table if exists repositories")
	if pub < 0 || repo < 0 || pub > repo {
		t.Fatal("0003_drop_github.sql must drop publications before repositories")
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st = openAt(t, path)
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("second open versions = %v", versions)
	}
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 3`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("version 3 rows = %d", count)
	}
	if tableNames(t, st.db)["repositories"] || tableNames(t, st.db)["publications"] {
		t.Fatal("second open recreated GitHub tables")
	}
}

func TestWorkspaceMigrationDoesNotDropPublications(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0002_workspace.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != migration0002 {
		t.Fatal("migrations/0002_workspace.sql drifted from the embedded migration")
	}
	sqlText := strings.ToLower(string(body))
	if strings.Contains(sqlText, "drop table") || strings.Contains(sqlText, "drop column") {
		t.Fatal("0002_workspace.sql drops existing tables or columns")
	}
	for _, table := range []string{"workspaces", "capabilities", "changesets", "changeset_files"} {
		if !strings.Contains(sqlText, "create table") || !strings.Contains(sqlText, table) {
			t.Fatalf("0002_workspace.sql does not create %s", table)
		}
	}
}

func TestOpenDoesNotReadMigrationsFromWorkingDirectory(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	migrations := filepath.Join(dir, "migrations")
	if err := os.Mkdir(migrations, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migrations, "0001_init.sql"), []byte("CREATE TABLE cwd_migration_marker (id TEXT);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migrations, "0002_workspace.sql"), []byte("CREATE TABLE cwd_migration_marker_v2 (id TEXT);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migrations, "0003_drop_github.sql"), []byte("CREATE TABLE cwd_migration_marker_v3 (id TEXT);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migrations, "0004_approval_audit.sql"), []byte("CREATE TABLE cwd_migration_marker_v4 (id TEXT);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	st := openAt(t, filepath.Join(t.TempDir(), "contextport.db"))
	names := tableNames(t, st.db)
	if names["cwd_migration_marker"] || names["cwd_migration_marker_v2"] || names["cwd_migration_marker_v3"] || names["cwd_migration_marker_v4"] {
		t.Fatal("Open applied SQL from the working directory")
	}
	if names["repositories"] || names["publications"] {
		t.Fatal("Open left GitHub tables in place")
	}
	requireTables(t, st.db, "workspaces", "capabilities", "changesets", "changeset_files")
	if versions := migrationVersions(t, st.db); len(versions) != 5 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 {
		t.Fatalf("versions = %v", versions)
	}
}

func TestMigrationRollsBackFailedStatement(t *testing.T) {
	st := openTest(t)
	err := applyMigration(context.Background(), st.db, migration{
		version: 99,
		sql:     "CREATE TABLE migration_probe (id TEXT); INSERT INTO missing_table (id) VALUES ('x');",
	})
	if err == nil {
		t.Fatal("expected migration error")
	}
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'migration_probe'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed migration left migration_probe")
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 99`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("failed migration recorded version 99 (%d rows)", n)
	}
}

func TestWorkspaceLifecycle(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	created, err := st.CreateWorkspace(ctx, "handbook", "/var/demo", false, 1048576, "docs/**", ".env")
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "handbook" || created.RootPath != "/var/demo" || created.HonorGitignore || created.MaxFileBytes != 1048576 || created.Allow != "docs/**" || created.Deny != ".env" || created.CreatedAt.IsZero() {
		t.Fatalf("workspace = %#v", created)
	}
	loaded, err := st.GetWorkspace(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ID != created.ID || loaded.RootPath != "/var/demo" || loaded.HonorGitignore || loaded.MaxFileBytes != 1048576 {
		t.Fatalf("loaded = %#v", loaded)
	}
	other, err := st.CreateWorkspace(ctx, "notes", "/var/notes", true, 32, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !other.HonorGitignore || other.MaxFileBytes != 32 {
		t.Fatalf("second workspace = %#v", other)
	}
	list, err := st.ListWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %#v", list)
	}
	if _, err := st.GetWorkspace(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing workspace error = %v", err)
	}
	if err := st.DeleteWorkspace(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetWorkspace(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted workspace error = %v", err)
	}
	if err := st.DeleteWorkspace(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
}

func TestCapabilityExpiredAndRevokedAreNotFound(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ws, err := st.CreateWorkspace(ctx, "demo", "/tmp/demo", true, 1048576, "", ".env")
	if err != nil {
		t.Fatal(err)
	}
	expires := now.Add(time.Hour)
	readCap, err := st.CreateCapability(ctx, ws.ID, "hash-read", "pref01", "read", expires, now)
	if err != nil {
		t.Fatal(err)
	}
	if readCap.WorkspaceID != ws.ID || readCap.TokenHash != "hash-read" || readCap.TokenPrefix != "pref01" || readCap.Scope != "read" || !readCap.ExpiresAt.Equal(expires) || readCap.RevokedAt != nil {
		t.Fatalf("capability = %#v", readCap)
	}
	if _, err := st.CreateCapability(ctx, ws.ID, "hash-propose", "pref02", "propose", expires, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCapability(ctx, ws.ID, "hash-apply", "pref03", "apply", expires, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCapability(ctx, ws.ID, "hash-read", "pref04", "read", expires, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate capability error = %v", err)
	}
	found, err := st.FindCapability(ctx, "hash-read", now)
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != readCap.ID || found.Scope != "read" {
		t.Fatalf("found = %#v", found)
	}
	if _, err := st.FindCapability(ctx, "hash-read", expires.Add(-time.Nanosecond)); err != nil {
		t.Fatalf("still active error = %v", err)
	}
	if _, err := st.FindCapability(ctx, "hash-read", expires); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired at deadline error = %v", err)
	}
	if _, err := st.FindCapability(ctx, "hash-read", expires.Add(time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired error = %v", err)
	}
	if _, err := st.FindCapability(ctx, "missing", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing capability error = %v", err)
	}
	if err := st.RevokeCapability(ctx, readCap.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FindCapability(ctx, "hash-read", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked error = %v", err)
	}
	if err := st.RevokeCapability(ctx, readCap.ID, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second revoke error = %v", err)
	}
	if err := st.DeleteWorkspace(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM capabilities`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("capabilities after workspace delete = %d", n)
	}
}

func TestChangesetIsScopedToWorkspace(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	workspaceA, err := st.CreateWorkspace(ctx, "a", "/tmp/a", true, 100, "", "")
	if err != nil {
		t.Fatal(err)
	}
	workspaceB, err := st.CreateWorkspace(ctx, "b", "/tmp/b", false, 200, "*.go", "")
	if err != nil {
		t.Fatal(err)
	}
	cap, err := st.CreateCapability(ctx, workspaceA.ID, "hash-a", "aaaaaa", "propose", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	expires := now.Add(24 * time.Hour)
	cs, err := st.CreateChangeset(ctx, workspaceA.ID, cap.ID, expires, now)
	if err != nil {
		t.Fatal(err)
	}
	if cs.WorkspaceID != workspaceA.ID || cs.CapabilityID != cap.ID || cs.Status != "open" || cs.Error != "" || !cs.CreatedAt.Equal(now) || !cs.ExpiresAt.Equal(expires) || cs.ValidatedAt != nil || cs.ApprovedAt != nil || cs.AppliedAt != nil {
		t.Fatalf("changeset = %#v", cs)
	}
	got, err := st.GetChangeset(ctx, cs.ID, workspaceA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != cs.ID || got.WorkspaceID != workspaceA.ID {
		t.Fatalf("get = %#v", got)
	}
	if _, err := st.GetChangeset(ctx, cs.ID, workspaceB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other workspace error = %v", err)
	}
	if _, err := st.GetChangeset(ctx, "missing", workspaceA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing changeset error = %v", err)
	}
	if err := st.UpsertChangesetFile(ctx, cs.ID, "notes/a.go", "create", "", "abc", 12); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChangesetFile(ctx, cs.ID, "readme.md", "replace", "base", "def", 14); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChangesetFile(ctx, cs.ID, "notes/a.go", "replace", "old", "eee", 15); err != nil {
		t.Fatal(err)
	}
	files, err := st.ListChangesetFiles(ctx, cs.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "notes/a.go" || files[0].Operation != "replace" || files[0].BaseSHA256 != "old" || files[0].StagedSHA256 != "eee" || files[0].SizeBytes != 15 || files[0].ResultSHA256 != "" || files[1].Path != "readme.md" {
		t.Fatalf("files = %#v", files)
	}
	validatedAt := now.Add(time.Minute)
	if err := st.UpdateChangesetStatus(ctx, cs.ID, workspaceA.ID, "validated", "checked", "", validatedAt); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetChangeset(ctx, cs.ID, workspaceA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "validated" || got.Error != "checked" || got.ValidatedAt == nil || !got.ValidatedAt.Equal(validatedAt) || got.ApprovedAt != nil {
		t.Fatalf("validated = %#v", got)
	}
	if err := st.UpdateChangesetStatus(ctx, cs.ID, workspaceB.ID, "applied", "nope", "", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross workspace update = %v", err)
	}
	got, err = st.GetChangeset(ctx, cs.ID, workspaceA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "validated" || got.AppliedAt != nil {
		t.Fatalf("status changed across workspaces: %#v", got)
	}
	approvedAt := validatedAt.Add(time.Minute)
	if err := st.UpdateChangesetStatus(ctx, cs.ID, workspaceA.ID, "approved", "", "", approvedAt); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetChangeset(ctx, cs.ID, workspaceA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "approved" || got.Error != "" || got.ApprovedAt == nil || !got.ApprovedAt.Equal(approvedAt) || got.ValidatedAt == nil {
		t.Fatalf("approved = %#v", got)
	}
	if err := st.DeleteChangeset(ctx, cs.ID, workspaceB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross workspace delete = %v", err)
	}
	if _, err := st.GetChangeset(ctx, cs.ID, workspaceA.ID); err != nil {
		t.Fatalf("changeset removed from the wrong workspace: %v", err)
	}
	if err := st.DeleteChangeset(ctx, cs.ID, workspaceA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetChangeset(ctx, cs.ID, workspaceA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted changeset error = %v", err)
	}
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM changeset_files WHERE changeset_id = ?`, cs.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("changeset files after delete = %d", n)
	}
}

func openTest(t *testing.T) *Store {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), "contextport.db"))
}

func openAt(t *testing.T, path string) *Store {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func sqliteDSN(path string) string {
	return "file:" + filepath.ToSlash(path) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
}

func requireTables(t *testing.T, db *sql.DB, want ...string) {
	t.Helper()
	names := tableNames(t, db)
	for _, name := range want {
		if !names[name] {
			t.Fatalf("missing table %s", name)
		}
	}
}

func tableNames(t *testing.T, db *sql.DB) map[string]bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func migrationVersions(t *testing.T, db *sql.DB) []int {
	t.Helper()
	rows, err := db.Query(`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var versions []int
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return versions
}

func assertSchemaMigrationsColumns(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(schema_migrations)`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	seen := map[string]struct {
		typ     string
		notnull int
		pk      int
	}{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		seen[name] = struct {
			typ     string
			notnull int
			pk      int
		}{typ: strings.ToUpper(typ), notnull: notnull, pk: pk}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	version, ok := seen["version"]
	if !ok || version.pk != 1 || version.typ != "INTEGER" {
		t.Fatalf("version column = %#v", seen)
	}
	applied, ok := seen["applied_at"]
	if !ok || applied.notnull != 1 || applied.typ != "TEXT" || applied.pk != 0 {
		t.Fatalf("applied_at column = %#v", seen)
	}
	if len(seen) != 2 {
		t.Fatalf("schema_migrations columns = %#v", seen)
	}
}
