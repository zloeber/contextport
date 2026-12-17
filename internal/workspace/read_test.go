package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
)

func TestTreeListsVisibleFiles(t *testing.T) {
	r, dir := newFixture(t, true)

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	readme := mustEntry(t, entries, "README.md")
	if readme.Type != "file" {
		t.Fatalf("README.md type = %q, want file", readme.Type)
	}
	data := readRepoFile(t, dir, "README.md")
	if readme.Size != int64(len(data)) {
		t.Fatalf("README.md size = %d, want %d", readme.Size, len(data))
	}
	if readme.SHA256 != sha256Hex(data) {
		t.Fatalf("README.md sha256 = %q, want %q", readme.SHA256, sha256Hex(data))
	}
	notes := mustEntry(t, entries, "notes/a.go")
	if notes.Type != "file" {
		t.Fatalf("notes/a.go type = %q, want file", notes.Type)
	}
	noteData := readRepoFile(t, dir, "notes/a.go")
	if notes.SHA256 != sha256Hex(noteData) {
		t.Fatalf("notes/a.go sha256 = %q, want %q", notes.SHA256, sha256Hex(noteData))
	}
	dirEntry := mustEntry(t, entries, "notes")
	if dirEntry.Type != "dir" {
		t.Fatalf("notes type = %q, want dir", dirEntry.Type)
	}
	if dirEntry.SHA256 != "" {
		t.Fatalf("notes sha256 = %q, want empty", dirEntry.SHA256)
	}
	mustEntry(t, entries, ".gitignore")
	if _, ok := lookupEntry(entries, ".env"); ok {
		t.Fatal("Tree included .env")
	}
	if _, ok := lookupEntry(entries, "ignored.txt"); ok {
		t.Fatal("Tree included ignored.txt")
	}
	if _, ok := lookupEntry(entries, ".git"); ok {
		t.Fatal("Tree included .git")
	}
	for _, e := range entries {
		if e.Path == "" || filepath.IsAbs(e.Path) || strings.Contains(e.Path, "..") {
			t.Fatalf("entry path = %q, want a relative path", e.Path)
		}
	}
}

func TestTreeHonorGitignoreFalseShowsIgnored(t *testing.T) {
	r, _ := newFixture(t, false)

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	ignored := mustEntry(t, entries, "ignored.txt")
	if ignored.Type != "file" || ignored.SHA256 == "" {
		t.Fatalf("ignored.txt = %+v, want a hashed file", ignored)
	}
	if _, ok := lookupEntry(entries, ".env"); ok {
		t.Fatal("Tree included .env with HonorGitignore false")
	}
}

func TestTreeAppliesNestedGitignore(t *testing.T) {
	r, dir := newFixture(t, true)
	ignore := "skip.go\n"
	if err := os.WriteFile(filepath.Join(dir, "notes", ".gitignore"), []byte(ignore), 0o644); err != nil {
		t.Fatalf("write notes/.gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "skip.go"), []byte("package skip\n"), 0o644); err != nil {
		t.Fatalf("write skip.go: %v", err)
	}

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	mustEntry(t, entries, "notes/a.go")
	if _, ok := lookupEntry(entries, "notes/skip.go"); ok {
		t.Fatal("Tree included notes/skip.go")
	}
}

func TestTreeHonorsGitignoreNegation(t *testing.T) {
	dir := initRepo(t)
	body := "*.log\n!keep.log\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(body), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "drop.log"), []byte("drop\n"), 0o644); err != nil {
		t.Fatalf("write drop.log: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.log"), []byte("keep\n"), 0o644); err != nil {
		t.Fatalf("write keep.log: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	mustEntry(t, entries, "keep.log")
	if _, ok := lookupEntry(entries, "drop.log"); ok {
		t.Fatal("Tree included drop.log")
	}
}

func TestTreeListsBinaryWithoutSHA256(t *testing.T) {
	r, dir := newFixture(t, true)
	png := []byte{0x89, 'P', 'N', 'G'}
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), png, 0o644); err != nil {
		t.Fatalf("write pic.png: %v", err)
	}

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	pic := mustEntry(t, entries, "pic.png")
	if pic.Type != "file" {
		t.Fatalf("pic.png type = %q, want file", pic.Type)
	}
	if pic.Size != int64(len(png)) {
		t.Fatalf("pic.png size = %d, want %d", pic.Size, len(png))
	}
	if pic.SHA256 != "" {
		t.Fatalf("pic.png sha256 = %q, want empty", pic.SHA256)
	}
}

func TestTreeOmitsOversizeFile(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write small.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte("ab"), 0o644); err != nil {
		t.Fatalf("write big.txt: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1})

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	mustEntry(t, entries, "small.txt")
	if _, ok := lookupEntry(entries, "big.txt"); ok {
		t.Fatal("Tree included big.txt")
	}
	if _, ok := lookupEntry(entries, "README.md"); ok {
		t.Fatal("Tree included oversize README.md")
	}
}

func TestTreeAppliesOperatorDeny(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "hidden.txt"), []byte("h\n"), 0o644); err != nil {
		t.Fatalf("write hidden.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shown.txt"), []byte("s\n"), 0o644); err != nil {
		t.Fatalf("write shown.txt: %v", err)
	}
	op, err := filter.NewPolicy("", "hidden.txt")
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576, Operator: op})

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	mustEntry(t, entries, "shown.txt")
	if _, ok := lookupEntry(entries, "hidden.txt"); ok {
		t.Fatal("Tree included hidden.txt")
	}
}

func TestTreeStopsAt10000Entries(t *testing.T) {
	dir := initBareTree(t)
	for i := 0; i <= 10000; i++ {
		name := sprintf05(i) + ".txt"
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(entries) != 10000 {
		t.Fatalf("Tree entries = %d, want 10000", len(entries))
	}
}

func TestBlobRejectsDeniedPaths(t *testing.T) {
	r, dir := newFixture(t, true)

	for _, rel := range []string{".env", "../.env", "%2e%2e/secret"} {
		blob, err := r.Blob(context.Background(), rel)
		if err == nil {
			t.Fatalf("Blob(%q) = %+v, want ErrNotFound", rel, blob)
		}
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Blob(%q) err = %v, want ErrNotFound", rel, err)
		}
		if errors.Is(err, policy.ErrPath) || errors.Is(err, policy.ErrMandatory) {
			t.Fatalf("Blob(%q) wrapped policy error: %v", rel, err)
		}
		assertOmitsPath(t, err, dir)
	}
}

func TestBlobReturnsFileBytesAndHash(t *testing.T) {
	r, dir := newFixture(t, true)
	data := readRepoFile(t, dir, "README.md")

	blob, err := r.Blob(context.Background(), "README.md")
	if err != nil {
		t.Fatalf("Blob: %v", err)
	}
	if blob.Path != "README.md" {
		t.Fatalf("Path = %q, want README.md", blob.Path)
	}
	if blob.Content != string(data) {
		t.Fatalf("Content = %q, want %q", blob.Content, data)
	}
	if blob.Size != int64(len(data)) {
		t.Fatalf("Size = %d, want %d", blob.Size, len(data))
	}
	if blob.SHA256 != sha256Hex(data) {
		t.Fatalf("SHA256 = %q, want %q", blob.SHA256, sha256Hex(data))
	}
}

func TestBlobRejectsNUL(t *testing.T) {
	r, dir := newFixture(t, true)
	if err := os.WriteFile(filepath.Join(dir, "zero.txt"), []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatalf("write zero.txt: %v", err)
	}

	blob, err := r.Blob(context.Background(), "zero.txt")
	if err == nil {
		t.Fatalf("Blob(zero.txt) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(zero.txt) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)

	entries, terr := r.Tree(context.Background())
	if terr != nil {
		t.Fatalf("Tree: %v", terr)
	}
	zero := mustEntry(t, entries, "zero.txt")
	if zero.SHA256 != "" {
		t.Fatalf("zero.txt sha256 = %q, want empty", zero.SHA256)
	}
}

func TestBlobRejectsInvalidUTF8(t *testing.T) {
	r, dir := newFixture(t, true)
	if err := os.WriteFile(filepath.Join(dir, "bad.txt"), []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatalf("write bad.txt: %v", err)
	}

	blob, err := r.Blob(context.Background(), "bad.txt")
	if err == nil {
		t.Fatalf("Blob(bad.txt) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(bad.txt) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)

	entries, terr := r.Tree(context.Background())
	if terr != nil {
		t.Fatalf("Tree: %v", terr)
	}
	bad := mustEntry(t, entries, "bad.txt")
	if bad.SHA256 != "" {
		t.Fatalf("bad.txt sha256 = %q, want empty", bad.SHA256)
	}
}

func TestBlobRejectsHighSeveritySecret(t *testing.T) {
	r, dir := newFixture(t, true)
	body := "package notes\nAKIAIOSFODNN7EXAMPLE\n"
	if err := os.WriteFile(filepath.Join(dir, "notes", "key.txt"), []byte(body), 0o644); err != nil {
		t.Fatalf("write key.txt: %v", err)
	}

	blob, err := r.Blob(context.Background(), "notes/key.txt")
	if err == nil {
		t.Fatalf("Blob(key.txt) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(key.txt) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)

	entries, terr := r.Tree(context.Background())
	if terr != nil {
		t.Fatalf("Tree: %v", terr)
	}
	key := mustEntry(t, entries, "notes/key.txt")
	if key.SHA256 != "" {
		t.Fatalf("notes/key.txt sha256 = %q, want empty", key.SHA256)
	}
}

func TestBlobAllowsMediumSeverityContent(t *testing.T) {
	r, dir := newFixture(t, true)
	body := "token = example\n"
	if err := os.WriteFile(filepath.Join(dir, "notes", "soft.txt"), []byte(body), 0o644); err != nil {
		t.Fatalf("write soft.txt: %v", err)
	}

	blob, err := r.Blob(context.Background(), "notes/soft.txt")
	if err != nil {
		t.Fatalf("Blob: %v", err)
	}
	if blob.Content != body {
		t.Fatalf("Content = %q, want %q", blob.Content, body)
	}
	if blob.SHA256 != sha256Hex([]byte(body)) {
		t.Fatalf("SHA256 = %q, want %q", blob.SHA256, sha256Hex([]byte(body)))
	}
}

func TestBlobRejectsBinary(t *testing.T) {
	r, dir := newFixture(t, true)
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatalf("write pic.png: %v", err)
	}

	blob, err := r.Blob(context.Background(), "pic.png")
	if err == nil {
		t.Fatalf("Blob(pic.png) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) || errors.Is(err, policy.ErrBinary) {
		t.Fatalf("Blob(pic.png) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)
}

func TestBlobRejectsOversize(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte("ab"), 0o644); err != nil {
		t.Fatalf("write big.txt: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1})

	blob, err := r.Blob(context.Background(), "big.txt")
	if err == nil {
		t.Fatalf("Blob(big.txt) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) || errors.Is(err, policy.ErrOversize) {
		t.Fatalf("Blob(big.txt) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)
}

func TestBlobFollowsSymlinkInsideRoot(t *testing.T) {
	r, dir := newFixture(t, true)
	if err := os.Symlink("README.md", filepath.Join(dir, "link.md")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	data := readRepoFile(t, dir, "README.md")

	blob, err := r.Blob(context.Background(), "link.md")
	if err != nil {
		t.Fatalf("Blob(link.md): %v", err)
	}
	if blob.Content != string(data) || blob.SHA256 != sha256Hex(data) {
		t.Fatalf("Blob(link.md) = %+v, want README bytes", blob)
	}
	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	link := mustEntry(t, entries, "link.md")
	if link.SHA256 != sha256Hex(data) {
		t.Fatalf("link.md sha256 = %q, want %q", link.SHA256, sha256Hex(data))
	}
}

func TestBlobAppliesTargetGitignore(t *testing.T) {
	dir := initRepo(t)
	notes := filepath.Join(dir, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(notes, ".gitignore"), []byte("skip.go\n"), 0o644); err != nil {
		t.Fatalf("write notes/.gitignore: %v", err)
	}
	body := []byte("package skip\n")
	if err := os.WriteFile(filepath.Join(notes, "skip.go"), body, 0o644); err != nil {
		t.Fatalf("write skip.go: %v", err)
	}
	if err := os.Symlink("notes/skip.go", filepath.Join(dir, "link.md")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	blob, err := r.Blob(context.Background(), "link.md")
	if err == nil {
		t.Fatalf("Blob(link.md) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(link.md) err = %v, want ErrNotFound", err)
	}

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	want := sha256Hex(body)
	for _, e := range entries {
		if e.SHA256 == want {
			t.Fatalf("Tree published skip.go hash on %s", e.Path)
		}
	}
	if link, ok := lookupEntry(entries, "link.md"); ok && link.SHA256 != "" {
		t.Fatalf("link.md sha256 = %q, want empty", link.SHA256)
	}
}

func TestBlobRejectsSymlinkOutsideRoot(t *testing.T) {
	r, dir := newFixture(t, true)
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "secret")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape.md")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	blob, err := r.Blob(context.Background(), "escape.md")
	if err == nil {
		t.Fatalf("Blob(escape.md) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(escape.md) err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)
	assertOmitsPath(t, err, outsideDir)

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if _, ok := lookupEntry(entries, "escape.md"); ok {
		t.Fatal("Tree included escape.md")
	}
}

func TestTreeSkipsFIFO(t *testing.T) {
	dir := initRepo(t)
	if err := unix.Mkfifo(filepath.Join(dir, "block"), 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	entries, err := r.Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("Tree returned a deadline error")
	}
	readme := mustEntry(t, entries, "README.md")
	if readme.SHA256 == "" {
		t.Fatal("README.md sha256 is empty")
	}
	if fifo, ok := lookupEntry(entries, "block"); ok {
		t.Fatalf("Tree included FIFO %+v", fifo)
	}
	blob, berr := r.Blob(context.Background(), "block")
	if berr == nil {
		t.Fatalf("Blob(block) = %+v, want ErrNotFound", blob)
	}
	if !errors.Is(berr, ErrNotFound) {
		t.Fatalf("Blob(block) err = %v, want ErrNotFound", berr)
	}
}

func TestSearchSkipsFIFO(t *testing.T) {
	dir := initRepo(t)
	if err := unix.Mkfifo(filepath.Join(dir, "block"), 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	matches, err := r.Search(context.Background(), "hello", "", false, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("Search returned a deadline error")
	}
	var found bool
	for _, m := range matches {
		if m.Path == "README.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("matches = %+v, want README.md", matches)
	}
}

func TestBlobReadsAncestorGitignoreOnly(t *testing.T) {
	dir := initRepo(t)
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0); err != nil {
		t.Fatalf("mkdir locked: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(locked, 0o755)
	})
	if err := os.Mkdir(filepath.Join(dir, "notes"), 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", ".gitignore"), []byte("skip.go\n"), 0o644); err != nil {
		t.Fatalf("write notes/.gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "a.go"), []byte("package notes\n"), 0o644); err != nil {
		t.Fatalf("write notes/a.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "skip.go"), []byte("package skip\n"), 0o644); err != nil {
		t.Fatalf("write notes/skip.go: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	blob, err := r.Blob(context.Background(), "README.md")
	if err != nil {
		t.Fatalf("Blob(README.md): %v", err)
	}
	if blob.Content == "" {
		t.Fatal("README.md content is empty")
	}
	notes, err := r.Blob(context.Background(), "notes/a.go")
	if err != nil {
		t.Fatalf("Blob(notes/a.go): %v", err)
	}
	if notes.Content != "package notes\n" {
		t.Fatalf("notes/a.go = %q", notes.Content)
	}
	skipped, err := r.Blob(context.Background(), "notes/skip.go")
	if err == nil {
		t.Fatalf("Blob(notes/skip.go) = %+v, want ErrNotFound", skipped)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Blob(notes/skip.go) err = %v, want ErrNotFound", err)
	}
	if _, err := r.Status(context.Background()); err != nil {
		t.Fatalf("Status: %v", err)
	}
}

func TestSearchFindsLiteralSubstring(t *testing.T) {
	r, dir := newFixture(t, true)

	matches, err := r.Search(context.Background(), "package", "", false, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var found bool
	for _, m := range matches {
		if m.Path == "notes/a.go" {
			found = true
			if m.Line != 1 {
				t.Fatalf("line = %d, want 1", m.Line)
			}
			if !strings.Contains(m.Snippet, "package") {
				t.Fatalf("snippet = %q, want package", m.Snippet)
			}
		}
		if filepath.IsAbs(m.Path) || strings.Contains(m.Path, dir) {
			t.Fatalf("match path = %q, want a relative path", m.Path)
		}
	}
	if !found {
		t.Fatalf("matches = %+v, want notes/a.go", matches)
	}
}

func TestSearchOmitsDeniedAndIgnored(t *testing.T) {
	r, _ := newFixture(t, true)

	denied, err := r.Search(context.Background(), "SECRET", "", false, 10)
	if err != nil {
		t.Fatalf("Search SECRET: %v", err)
	}
	if len(denied) != 0 {
		t.Fatalf("SECRET matches = %+v, want none", denied)
	}
	ignored, err := r.Search(context.Background(), "nope", "", false, 10)
	if err != nil {
		t.Fatalf("Search nope: %v", err)
	}
	if len(ignored) != 0 {
		t.Fatalf("nope matches = %+v, want none", ignored)
	}
}

func TestSearchOmitsHighSeverityFile(t *testing.T) {
	r, dir := newFixture(t, true)
	body := "package notes\nAKIAIOSFODNN7EXAMPLE\n"
	if err := os.WriteFile(filepath.Join(dir, "notes", "key.txt"), []byte(body), 0o644); err != nil {
		t.Fatalf("write key.txt: %v", err)
	}

	matches, err := r.Search(context.Background(), "package", "", false, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	for _, m := range matches {
		if m.Path == "notes/key.txt" {
			t.Fatalf("matches = %+v, included high-severity file", matches)
		}
	}
	var found bool
	for _, m := range matches {
		if m.Path == "notes/a.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("matches = %+v, want notes/a.go", matches)
	}
}

func TestSearchUsesCallerMax(t *testing.T) {
	dir := initRepo(t)
	body := "hit\nmiss\nhit\nhit\n"
	if err := os.WriteFile(filepath.Join(dir, "hits.txt"), []byte(body), 0o644); err != nil {
		t.Fatalf("write hits.txt: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	matches, err := r.Search(context.Background(), "hit", "", false, 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches = %+v, want 2", matches)
	}
	if matches[0].Line != 1 || matches[1].Line != 3 {
		t.Fatalf("lines = %d,%d, want 1,3", matches[0].Line, matches[1].Line)
	}
	none, err := r.Search(context.Background(), "hit", "", false, 0)
	if err != nil {
		t.Fatalf("Search max 0: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("max 0 matches = %+v, want none", none)
	}
}

func TestSearchUnderLimitsPath(t *testing.T) {
	r, _ := newFixture(t, true)

	matches, err := r.Search(context.Background(), "package", "notes", false, 10)
	if err != nil {
		t.Fatalf("Search under notes: %v", err)
	}
	if len(matches) != 1 || matches[0].Path != "notes/a.go" {
		t.Fatalf("matches = %+v, want notes/a.go", matches)
	}
	other, err := r.Search(context.Background(), "hello", "notes", false, 10)
	if err != nil {
		t.Fatalf("Search hello under notes: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("matches = %+v, want none", other)
	}
}

func TestSearchRejectsBadPattern(t *testing.T) {
	r, dir := newFixture(t, true)

	matches, err := r.Search(context.Background(), "[", "", true, 10)
	if err == nil {
		t.Fatalf("Search = %+v, want pattern error", matches)
	}
	if errors.Is(err, ErrNotFound) {
		t.Fatalf("Search err = %v, want a pattern error", err)
	}
	assertOmitsPath(t, err, dir)
}

func TestSearchRegexFindsMatch(t *testing.T) {
	r, _ := newFixture(t, true)

	matches, err := r.Search(context.Background(), `package\s+notes`, "", true, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 1 || matches[0].Path != "notes/a.go" {
		t.Fatalf("matches = %+v, want notes/a.go", matches)
	}
}

func TestSearchLiteralIsNotRegex(t *testing.T) {
	r, _ := newFixture(t, true)

	matches, err := r.Search(context.Background(), "a.go", "", false, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("matches = %+v, want none", matches)
	}
}

func TestSearchRejectsTraversalUnder(t *testing.T) {
	r, dir := newFixture(t, true)

	matches, err := r.Search(context.Background(), "package", "../..", false, 10)
	if err == nil {
		t.Fatalf("Search = %+v, want ErrNotFound", matches)
	}
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Search err = %v, want ErrNotFound", err)
	}
	assertOmitsPath(t, err, dir)
}

func TestSearchWalksAtMost10000Files(t *testing.T) {
	dir := initBareTree(t)
	for i := 0; i <= 10000; i++ {
		name := sprintf05(i) + ".txt"
		if err := os.WriteFile(filepath.Join(dir, name), []byte("NEEDLE\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	matches, err := r.Search(context.Background(), "NEEDLE", "", false, 20000)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 10000 {
		t.Fatalf("matches = %d, want 10000", len(matches))
	}
}

func TestSearchStopsWhenContextDone(t *testing.T) {
	r, _ := newFixture(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	matches, err := r.Search(ctx, "package", "", false, 10)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Search err = %v, matches %+v, want canceled", err, matches)
	}
}

func TestStatusOmitsDeniedUntrackedPath(t *testing.T) {
	r, dir := newFixture(t, true)

	meta, err := r.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	assertOmitsPath(t, err, dir)
	if meta.Branch != "main" {
		t.Fatalf("Branch = %q, want main", meta.Branch)
	}
	assertHead(t, meta.Head)
	if !meta.Dirty {
		t.Fatal("Dirty = false, want true")
	}
	var sawNotes, sawIgnore bool
	for _, e := range meta.Entries {
		if e.Path == ".env" || strings.HasPrefix(e.Path, ".env") || filepath.IsAbs(e.Path) {
			t.Fatalf("entry = %+v, want .env omitted", e)
		}
		if strings.Contains(e.Path, dir) {
			t.Fatalf("entry path = %q contains root", e.Path)
		}
		if (e.Path == "notes" || e.Path == "notes/a.go") && e.Code == "??" {
			sawNotes = true
		}
		if e.Path == ".gitignore" && e.Code == "??" {
			sawIgnore = true
		}
	}
	if !sawNotes || !sawIgnore {
		t.Fatalf("entries = %+v, want notes and .gitignore", meta.Entries)
	}
}

func TestStatusClearsDirtyWhenOnlyDeniedPathsChange(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	meta, err := r.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(meta.Entries) != 0 {
		t.Fatalf("entries = %+v, want none", meta.Entries)
	}
	if meta.Dirty {
		t.Fatal("Dirty = true, want false")
	}
}

func TestReaderNewMissingDirectoryOmitsRoot(t *testing.T) {
	parent := t.TempDir()
	missing := filepath.Join(parent, "missing")

	reader, err := New(missing, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})
	if err == nil {
		t.Fatalf("New(missing) = %+v, want error", reader)
	}
	text := err.Error()
	if text != "workspace root is not usable" {
		t.Fatalf("New error = %q, want %q", text, "workspace root is not usable")
	}
	if strings.Contains(text, parent) {
		t.Fatalf("New error %q contains %q", text, parent)
	}
	resolved, rerr := filepath.EvalSymlinks(parent)
	if rerr == nil && resolved != parent && strings.Contains(text, resolved) {
		t.Fatalf("New error %q contains %q", text, resolved)
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		t.Fatalf("New error %q wraps a path error", text)
	}
}

func TestStatusRejectsBareRepository(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "--bare")
	r := openReader(t, dir, policy.Options{HonorGitignore: true, MaxFileBytes: 1048576})

	meta, err := r.Status(context.Background())
	if err == nil {
		t.Fatalf("Status(bare) = %+v, want error", meta)
	}
	assertOmitsPath(t, err, dir)
}

func newFixture(t *testing.T, honorGitignore bool) (*Reader, string) {
	t.Helper()
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.txt\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("nope\n"), 0o644); err != nil {
		t.Fatalf("write ignored.txt: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "notes"), 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "a.go"), []byte("package notes\n"), 0o644); err != nil {
		t.Fatalf("write notes/a.go: %v", err)
	}
	return openReader(t, dir, policy.Options{HonorGitignore: honorGitignore, MaxFileBytes: 1048576}), dir
}

func openReader(t *testing.T, dir string, opt policy.Options) *Reader {
	t.Helper()
	r, err := New(dir, opt)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func initBareTree(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	return dir
}

func readRepoFile(t *testing.T, dir, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return data
}

func mustEntry(t *testing.T, entries []Entry, rel string) Entry {
	t.Helper()
	e, ok := lookupEntry(entries, rel)
	if !ok {
		t.Fatalf("entries missing %s: %+v", rel, entries)
	}
	return e
}

func lookupEntry(entries []Entry, rel string) (Entry, bool) {
	for _, e := range entries {
		if e.Path == rel {
			return e, true
		}
	}
	return Entry{}, false
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sprintf05(n int) string {
	const digits = "0123456789"
	buf := []byte{'0', '0', '0', '0', '0'}
	for i := 4; i >= 0; i-- {
		buf[i] = digits[n%10]
		n /= 10
	}
	return string(buf)
}

func assertOmitsPath(t *testing.T, err error, dir string) {
	t.Helper()
	if err == nil {
		return
	}
	text := err.Error()
	if dir != "" && strings.Contains(text, dir) {
		t.Fatalf("error %q contains %q", text, dir)
	}
	resolved, rerr := filepath.EvalSymlinks(dir)
	if rerr == nil && resolved != dir && strings.Contains(text, resolved) {
		t.Fatalf("error %q contains %q", text, resolved)
	}
}
