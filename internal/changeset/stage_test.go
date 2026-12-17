package changeset

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/store"
)

func TestStageCreateLeavesWorkTreeUntouched(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, 24*time.Hour)
	dir := filepath.Join(fx.data, "staging", cs.ID)
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat staging: %v", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("staging mode = %o", info.Mode().Perm())
	}
	rel, err := filepath.Rel(fx.root, dir)
	if err != nil || !strings.HasPrefix(rel, "..") {
		t.Fatalf("staging dir %s is inside the work tree", dir)
	}

	before := readRepoFile(t, fx.root, "README.md")
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:      "notes/draft.txt",
		Operation: "create",
		Content:   []byte("draft\n"),
	}); err != nil {
		t.Fatalf("stage create: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(err) {
		t.Fatalf("create wrote the work tree: %v", err)
	}
	if !bytes.Equal(readRepoFile(t, fx.root, "README.md"), before) {
		t.Fatalf("README.md changed")
	}
	staged := readRepoFile(t, dir, filepath.Join("notes", "draft.txt"))
	if !bytes.Equal(staged, []byte("draft\n")) {
		t.Fatalf("staged bytes = %q", staged)
	}
	status := gitPorcelain(t, fx.root)
	if strings.Contains(status, "draft.txt") {
		t.Fatalf("git status shows draft.txt: %q", status)
	}

	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(err) {
		t.Fatalf("validate wrote the work tree: %v", err)
	}
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "validated" {
		t.Fatalf("status = %q", loaded.Status)
	}
	diff, err := fx.stager.Diff(t.Context(), fx.ws, cs.ID)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, "notes/draft.txt") || !strings.Contains(diff, "\n+draft\n") {
		t.Fatalf("diff = %q", diff)
	}
	if strings.Contains(diff, fx.root) {
		t.Fatalf("diff contains the workspace root")
	}

	if err := fx.stager.Delete(t.Context(), fx.ws.ID, cs.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("staging dir remains: %v", err)
	}
	if _, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted changeset err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(err) {
		t.Fatalf("delete wrote the work tree: %v", err)
	}
}

func TestStageReplaceKeepsTheWorkTreeAndRepeatsThePath(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, "README.md")
	base := sumHex(original)
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: base,
		Content:    []byte("first\n"),
	}); err != nil {
		t.Fatalf("stage replace: %v", err)
	}
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: base,
		Content:    []byte("second\n"),
	}); err != nil {
		t.Fatalf("stage replace again: %v", err)
	}
	if !bytes.Equal(readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("replace wrote the work tree")
	}
	files, err := fx.st.ListChangesetFiles(t.Context(), cs.ID)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(files) != 1 || files[0].Path != "README.md" || files[0].Operation != "replace" || files[0].BaseSHA256 != base {
		t.Fatalf("files = %+v", files)
	}
	if files[0].StagedSHA256 != sumHex([]byte("second\n")) || files[0].SizeBytes != int64(len("second\n")) {
		t.Fatalf("staged hash = %s size = %d", files[0].StagedSHA256, files[0].SizeBytes)
	}
	staged := readRepoFile(t, filepath.Join(fx.data, "staging", cs.ID), "README.md")
	if !bytes.Equal(staged, []byte("second\n")) {
		t.Fatalf("staged copy = %q", staged)
	}
	diff, err := fx.stager.Diff(t.Context(), fx.ws, cs.ID)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(diff, "\n-hello\n") || !strings.Contains(diff, "\n+second\n") || strings.Contains(diff, "\n+first\n") {
		t.Fatalf("diff = %q", diff)
	}
	if strings.Contains(diff, fx.root) {
		t.Fatalf("diff contains the workspace root")
	}
}

func TestValidateHashMismatchDoesNotWrite(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, "README.md")
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: sumHex([]byte("different\n")),
		Content:    []byte("staged\n"),
	}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	err := fx.stager.Validate(t.Context(), fx.ws, cs.ID)
	var conflict *Conflict
	if !errors.As(err, &conflict) {
		t.Fatalf("validate err = %v", err)
	}
	if conflict.Path != "README.md" || conflict.CurrentSHA256 != sumHex(original) {
		t.Fatalf("conflict = %+v", conflict)
	}
	if strings.Contains(conflict.Error(), fx.root) {
		t.Fatalf("conflict error contains the workspace root")
	}
	if !bytes.Equal(readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("mismatch wrote the work tree")
	}
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "open" {
		t.Fatalf("status = %q", loaded.Status)
	}
}

func TestStageRejectsDotEnv(t *testing.T) {
	fx := newStageFixture(t)
	writeRepoFile(t, filepath.Join(fx.root, ".env"), "SECRET=1\n")
	cs := fx.open(t, time.Hour)
	err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       ".env",
		Operation:  "replace",
		BaseSHA256: sumHex([]byte("SECRET=1\n")),
		Content:    []byte("SECRET=2\n"),
	})
	var rej *Rejection
	if !errors.As(err, &rej) {
		t.Fatalf("stage .env err = %v", err)
	}
	if rej.Code != "mandatory-deny" || rej.Path != ".env" {
		t.Fatalf("rejection = %+v", rej)
	}
	if strings.Contains(rej.Error(), fx.root) || strings.Contains(rej.Error(), "SECRET") {
		t.Fatalf("rejection leaks the root or the file bytes: %s", rej.Error())
	}
	if !bytes.Equal(readRepoFile(t, fx.root, ".env"), []byte("SECRET=1\n")) {
		t.Fatalf(".env was modified")
	}
	files, err := fx.st.ListChangesetFiles(t.Context(), cs.ID)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("files = %+v", files)
	}
}

func TestStageRejectsHighSeverityContent(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:      "notes/keys.txt",
		Operation: "create",
		Content:   []byte("aws AKIAIOSFODNN7EXAMPLE\n"),
	})
	var rej *Rejection
	if !errors.As(err, &rej) {
		t.Fatalf("stage secret err = %v", err)
	}
	if rej.Code != "secretscan" || rej.Path != "notes/keys.txt" {
		t.Fatalf("rejection = %+v", rej)
	}
	if _, statErr := os.Stat(filepath.Join(fx.root, "notes", "keys.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("secret create wrote the work tree: %v", statErr)
	}
}

func TestProposeAndApplyCannotWriteVCSMetadata(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, ".gitignore")
	cases := []File{
		{Path: ".gitignore", Operation: "replace", BaseSHA256: sumHex(original), Content: []byte("ignored.txt\n*.tmp\n")},
		{Path: "notes/.gitattributes", Operation: "create", Content: []byte("* text\n")},
		{Path: ".GITIGNORE", Operation: "create", Content: []byte("*\n")},
	}
	for _, file := range cases {
		err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, file)
		var rej *Rejection
		if !errors.As(err, &rej) || rej.Code != "vcs-metadata" {
			t.Fatalf("stage %s err = %v", file.Path, err)
		}
		if strings.Contains(err.Error(), fx.root) {
			t.Fatalf("rejection contains the workspace root: %s", err.Error())
		}
	}
	if !bytes.Equal(readRepoFile(t, fx.root, ".gitignore"), original) {
		t.Fatalf(".gitignore changed")
	}
	if _, statErr := os.Stat(filepath.Join(fx.root, "notes", ".gitattributes")); !os.IsNotExist(statErr) {
		t.Fatalf("created .gitattributes: %v", statErr)
	}
	files, err := fx.st.ListChangesetFiles(t.Context(), cs.ID)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("files = %+v", files)
	}
}

func TestVCSMetadataOptInStillHonorsMandatoryDeny(t *testing.T) {
	fx := newStageFixture(t)
	fx.stager.AllowVCSMetadataWrites = true
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, ".gitignore")
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       ".gitignore",
		Operation:  "replace",
		BaseSHA256: sumHex(original),
		Content:    []byte("ignored.txt\n*.tmp\n"),
	}); err != nil {
		t.Fatalf("opt-in stage .gitignore: %v", err)
	}
	if !bytes.Equal(readRepoFile(t, fx.root, ".gitignore"), original) {
		t.Fatalf("opt-in wrote the work tree")
	}
	writeRepoFile(t, filepath.Join(fx.root, ".env"), "SECRET=1\n")
	err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:       ".env",
		Operation:  "replace",
		BaseSHA256: sumHex([]byte("SECRET=1\n")),
		Content:    []byte("SECRET=2\n"),
	})
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Code != "mandatory-deny" {
		t.Fatalf("opt-in .env err = %v", err)
	}
}

func TestApprovalPreviewHidesFilteredDiff(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	writeRepoFile(t, filepath.Join(fx.root, "ignored.txt"), "present\n")
	secret := []byte("secret-hidden\n")
	if err := fx.st.UpsertChangesetFile(t.Context(), cs.ID, "ignored.txt", "replace", sumHex([]byte("present\n")), sumHex(secret), int64(len(secret))); err != nil {
		t.Fatalf("upsert ignored: %v", err)
	}
	dir, err := fx.stager.stagingDir(cs.ID)
	if err != nil {
		t.Fatalf("staging dir: %v", err)
	}
	dest, err := stagedPath(dir, "ignored.txt")
	if err != nil {
		t.Fatalf("staged path: %v", err)
	}
	if err := writeStaged(dest, secret); err != nil {
		t.Fatalf("write staged: %v", err)
	}
	preview, err := fx.stager.ApprovalPreview(t.Context(), fx.ws, cs.ID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	var sawReadme, sawIgnored bool
	for _, file := range preview {
		if strings.Contains(file.Diff, "secret-hidden") || strings.Contains(file.Path, fx.root) {
			t.Fatalf("preview leaked hidden bytes or the root: %+v", file)
		}
		if file.Path == "README.md" && file.Operation == "replace" && strings.Contains(file.Diff, "goodbye") {
			sawReadme = true
		}
		if file.Path == "ignored.txt" && file.Operation == "replace" && file.Diff == "" {
			sawIgnored = true
		}
	}
	if !sawReadme || !sawIgnored {
		t.Fatalf("preview = %+v", preview)
	}
}

type stageFixture struct {
	root   string
	data   string
	st     *store.Store
	ws     store.Workspace
	cap    store.Capability
	stager *Stager
}

func newStageFixture(t *testing.T) stageFixture {
	t.Helper()
	root := initStageRepo(t)
	data := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(t.Context(), "local-notes", root, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}
	now := time.Now().UTC()
	capRow, err := st.CreateCapability(t.Context(), ws.ID, hash, prefix, "propose", now.Add(time.Hour), now)
	if err != nil {
		t.Fatalf("create capability: %v", err)
	}
	_ = raw
	return stageFixture{
		root: root,
		data: data,
		st:   st,
		ws:   ws,
		cap:  capRow,
		stager: &Stager{
			Store:   st,
			DataDir: data,
		},
	}
}

func (f stageFixture) open(t *testing.T, ttl time.Duration) store.Changeset {
	t.Helper()
	cs, err := f.stager.Create(t.Context(), f.ws.ID, f.cap.ID, ttl)
	if err != nil {
		t.Fatalf("create changeset: %v", err)
	}
	if cs.Status != "open" || cs.WorkspaceID != f.ws.ID {
		t.Fatalf("changeset = %+v", cs)
	}
	return cs
}

func initStageRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("git is required")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	writeRepoFile(t, filepath.Join(dir, "README.md"), "hello\n")
	writeRepoFile(t, filepath.Join(dir, "notes", "a.go"), "package notes\n")
	writeRepoFile(t, filepath.Join(dir, ".gitignore"), "ignored.txt\n")
	stageGit(t, dir, "init", "-b", "main")
	stageGit(t, dir, "add", "README.md", "notes/a.go", ".gitignore")
	stageGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}

func writeRepoFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", filepath.Base(path), err)
	}
}

func readRepoFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

func gitPorcelain(t *testing.T, dir string) string {
	t.Helper()
	return stageGit(t, dir, "status", "--porcelain")
}

func stageGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	cmd.Env = append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

func sumHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
