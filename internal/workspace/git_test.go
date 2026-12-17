package workspace

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectCleanRepository(t *testing.T) {
	dir := initRepo(t)

	meta, err := Inspect(context.Background(), dir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if meta.Branch != "main" {
		t.Fatalf("Branch = %q, want main", meta.Branch)
	}
	assertHead(t, meta.Head)
	if meta.Dirty {
		t.Fatalf("Dirty = true, entries %+v", meta.Entries)
	}
	if len(meta.Entries) != 0 {
		t.Fatalf("Entries = %+v, want none", meta.Entries)
	}
}

func TestInspectUntrackedFile(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("write extra.txt: %v", err)
	}

	meta, err := Inspect(context.Background(), dir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !meta.Dirty {
		t.Fatal("Dirty = false, want true")
	}
	if len(meta.Entries) != 1 {
		t.Fatalf("Entries = %+v, want one", meta.Entries)
	}
	if meta.Entries[0].Path != "extra.txt" || meta.Entries[0].Code != "??" {
		t.Fatalf("entry = %+v, want extra.txt ??", meta.Entries[0])
	}
	assertRelative(t, meta.Entries)
}

func TestInspectLinkedWorktree(t *testing.T) {
	repo := initRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, repo, "worktree", "add", "-b", "feature", wt)
	if err := os.WriteFile(filepath.Join(wt, "extra.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("write extra.txt: %v", err)
	}

	meta, err := Inspect(context.Background(), wt)
	if err != nil {
		t.Fatalf("Inspect(worktree): %v", err)
	}
	if meta.Branch != "feature" {
		t.Fatalf("Branch = %q, want feature", meta.Branch)
	}
	wantHead := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD"))
	if meta.Head != wantHead {
		t.Fatalf("Head = %q, want %q", meta.Head, wantHead)
	}
	assertHead(t, meta.Head)
	if !meta.Dirty {
		t.Fatal("Dirty = false, want true")
	}
	if len(meta.Entries) != 1 || meta.Entries[0].Path != "extra.txt" || meta.Entries[0].Code != "??" {
		t.Fatalf("Entries = %+v, want extra.txt ??", meta.Entries)
	}
	assertRelative(t, meta.Entries)
}

func TestInspectBareRepository(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "--bare")

	meta, err := Inspect(context.Background(), dir)
	if err == nil {
		t.Fatalf("Inspect(bare) = %+v, want error", meta)
	}
	assertErrorOmitsRoot(t, err, dir)
}

func TestInspectNonRepoErrorOmitsRoot(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()

	meta, err := Inspect(context.Background(), dir)
	if err == nil {
		t.Fatalf("Inspect(non-repo) = %+v, want error", meta)
	}
	assertErrorOmitsRoot(t, err, dir)
}

func TestInspectMissingDirectoryOmitsRoot(t *testing.T) {
	requireGit(t)
	parent := t.TempDir()
	missing := filepath.Join(parent, "missing")

	meta, err := Inspect(context.Background(), missing)
	if err == nil {
		t.Fatalf("Inspect(missing) = %+v, want error", meta)
	}
	assertErrorOmitsRoot(t, err, parent)
}

func TestInspectDoesNotChangeHeadOrDirtyFile(t *testing.T) {
	dir := initRepo(t)
	dirty := filepath.Join(dir, "dirty.txt")
	content := []byte("dirty\n")
	if err := os.WriteFile(dirty, content, 0o644); err != nil {
		t.Fatalf("write dirty.txt: %v", err)
	}
	headBefore := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	statusBefore := runGit(t, dir, "status", "--porcelain=v1", "-z", "--untracked-files=normal")

	meta, err := Inspect(context.Background(), dir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	headAfter := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	statusAfter := runGit(t, dir, "status", "--porcelain=v1", "-z", "--untracked-files=normal")
	if headBefore != headAfter {
		t.Fatalf("HEAD changed from %q to %q", headBefore, headAfter)
	}
	if statusBefore != statusAfter {
		t.Fatalf("status changed from %q to %q", statusBefore, statusAfter)
	}
	got, err := os.ReadFile(dirty)
	if err != nil {
		t.Fatalf("read dirty.txt: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("dirty.txt = %q, want %q", got, content)
	}
	if meta.Head != headBefore {
		t.Fatalf("Head = %q, want %q", meta.Head, headBefore)
	}
	if !meta.Dirty {
		t.Fatal("Dirty = false, want true")
	}
	assertRelative(t, meta.Entries)
}

func TestInspectDoesNotRunHooks(t *testing.T) {
	dir := initRepo(t)
	outside := t.TempDir()
	marker := filepath.Join(outside, "marker")
	script := filepath.Join(outside, "hook.sh")
	body := "#!/bin/sh\ntouch " + shellSingle(marker) + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write hook: %v", err)
	}
	if err := exec.Command(script).Run(); err != nil {
		t.Fatalf("run hook: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("hook script did not create marker: %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatalf("remove marker: %v", err)
	}

	runGit(t, dir, "config", "core.fsmonitor", script)
	runGit(t, dir, "config", "core.hooksPath", script)

	if _, err := Inspect(context.Background(), dir); err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("hook marker was created")
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat marker: %v", err)
	}
}

func TestInspectDetachedHEAD(t *testing.T) {
	dir := initRepo(t)
	runGit(t, dir, "checkout", "--detach")

	meta, err := Inspect(context.Background(), dir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if meta.Branch != "HEAD" {
		t.Fatalf("Branch = %q, want HEAD", meta.Branch)
	}
	wantHead := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	if meta.Head != wantHead {
		t.Fatalf("Head = %q, want %q", meta.Head, wantHead)
	}
	assertHead(t, meta.Head)
	if meta.Dirty {
		t.Fatalf("Dirty = true, entries %+v", meta.Entries)
	}
}

func TestInspectRenameStoresRelativePath(t *testing.T) {
	dir := initRepo(t)
	runGit(t, dir, "mv", "README.md", "renamed.md")
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("o\n"), 0o644); err != nil {
		t.Fatalf("write other.txt: %v", err)
	}

	meta, err := Inspect(context.Background(), dir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !meta.Dirty {
		t.Fatal("Dirty = false, want true")
	}
	if len(meta.Entries) != 2 {
		t.Fatalf("Entries = %+v, want renamed.md and other.txt", meta.Entries)
	}
	var sawRename, sawOther bool
	for _, e := range meta.Entries {
		switch e.Path {
		case "renamed.md":
			if e.Code != "R " {
				t.Fatalf("rename code = %q, want \"R \"", e.Code)
			}
			sawRename = true
		case "other.txt":
			if e.Code != "??" {
				t.Fatalf("other.txt code = %q, want ??", e.Code)
			}
			sawOther = true
		default:
			t.Fatalf("unexpected entry %+v", e)
		}
	}
	if !sawRename || !sawOther {
		t.Fatalf("Entries = %+v, want renamed.md and other.txt", meta.Entries)
	}
	assertRelative(t, meta.Entries)
}

func TestInspectSymlinkedRoot(t *testing.T) {
	dir := initRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	meta, err := Inspect(context.Background(), link)
	if err != nil {
		t.Fatalf("Inspect(symlink): %v", err)
	}
	if meta.Branch != "main" {
		t.Fatalf("Branch = %q, want main", meta.Branch)
	}
	assertHead(t, meta.Head)
	if meta.Dirty {
		t.Fatalf("Dirty = true, entries %+v", meta.Entries)
	}
}

func TestInspectRejectsSubdirectory(t *testing.T) {
	dir := initRepo(t)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}

	meta, err := Inspect(context.Background(), sub)
	if err == nil {
		t.Fatalf("Inspect(subdir) = %+v, want error", meta)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("git is required")
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = testGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

func testGitEnv() []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "GIT_") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
}

func assertHead(t *testing.T, head string) {
	t.Helper()
	if len(head) != 40 {
		t.Fatalf("Head = %q, want 40 hex chars", head)
	}
	for _, c := range head {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		default:
			t.Fatalf("Head = %q, want 40 hex chars", head)
		}
	}
}

func assertErrorOmitsRoot(t *testing.T, err error, dir string) {
	t.Helper()
	text := err.Error()
	if strings.Contains(text, dir) {
		t.Fatalf("Inspect error %q contains root %q", text, dir)
	}
	resolved, rerr := filepath.EvalSymlinks(dir)
	if rerr == nil && resolved != dir && strings.Contains(text, resolved) {
		t.Fatalf("Inspect error %q contains root %q", text, resolved)
	}
	if strings.Contains(text, "fatal:") {
		t.Fatalf("Inspect error %q includes git stderr", text)
	}
}

func assertRelative(t *testing.T, entries []StatusEntry) {
	t.Helper()
	for _, e := range entries {
		if e.Path == "" || filepath.IsAbs(e.Path) {
			t.Fatalf("entry path = %q, want a relative path", e.Path)
		}
	}
}

func shellSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
