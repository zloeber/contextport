package policy

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestRootOpenRejectsMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	root, err := Open(dir)
	if err == nil || root != nil {
		t.Fatalf("Open(missing) = %#v, %v; want error", root, err)
	}
}

func TestRootPathIsSymlinkResolved(t *testing.T) {
	parent := t.TempDir()
	real := filepath.Join(parent, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatalf("mkdir real: %v", err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	root, err := Open(link)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if root.Path() != want {
		t.Fatalf("Path() = %q, want %q", root.Path(), want)
	}
}

func TestRootResolveFileInsideRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write ok.txt: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("ok.txt", false)
	if err != nil {
		t.Fatalf("Resolve(ok.txt) error = %v", err)
	}
	rel, err := filepath.Rel(root.Path(), got)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Resolve(ok.txt) = %q, rel %q escapes root", got, rel)
	}
	if rel != "ok.txt" {
		t.Fatalf("Resolve(ok.txt) rel = %q, want ok.txt", rel)
	}
}

func TestRootResolveRejectsParentTraversal(t *testing.T) {
	root, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("../outside", false)
	if err != ErrPath || got != "" {
		t.Fatalf("Resolve(../outside) = %q, %v; want empty, ErrPath", got, err)
	}
	got, err = root.Resolve("nested/../../outside", true)
	if err != ErrPath || got != "" {
		t.Fatalf("Resolve(nested/../../outside) = %q, %v; want empty, ErrPath", got, err)
	}
}

func TestRootResolveRejectsSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	outside := filepath.Join(parent, "secret")
	if err := os.WriteFile(outside, []byte("nope"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	if err := os.Symlink("../secret", filepath.Join(dir, "escape")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("escape", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(escape, true) = %q, %v; want error", got, err)
	}
	got, err = root.Resolve("escape", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(escape, false) = %q, %v; want error", got, err)
	}
}

func TestRootResolveInsideSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "target.txt"), []byte("in"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Symlink("target.txt", filepath.Join(dir, "inside")); err != nil {
		t.Fatalf("symlink inside: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("inside", true)
	if err != nil {
		t.Fatalf("Resolve(inside, true) error = %v", err)
	}
	rel, err := filepath.Rel(root.Path(), got)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Resolve(inside, true) = %q, rel %q escapes root", got, rel)
	}
	if rel != "target.txt" {
		t.Fatalf("Resolve(inside, true) rel = %q, want target.txt", rel)
	}
	got, err = root.Resolve("inside", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(inside, false) = %q, %v; want error", got, err)
	}
}

func TestRootResolveRejectsSubdirSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "root")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	outside := filepath.Join(parent, "outside")
	if err := os.WriteFile(outside, []byte("nope"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	// ../outside is the brief's link text. From sub/ it does not name parent/outside.
	if err := os.Symlink("../outside", filepath.Join(dir, "sub", "link")); err != nil {
		t.Fatalf("symlink link: %v", err)
	}
	// ../../outside is the path that actually names the file outside the root.
	if err := os.Symlink("../../outside", filepath.Join(dir, "sub", "escape")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("sub/link", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(sub/link, true) = %q, %v; want error", got, err)
	}
	got, err = root.Resolve("sub/link", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(sub/link, false) = %q, %v; want error", got, err)
	}
	got, err = root.Resolve("sub/escape", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(sub/escape, true) = %q, %v; want error", got, err)
	}
	got, err = root.Resolve("sub/escape", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(sub/escape, false) = %q, %v; want error", got, err)
	}
}

func TestRootResolveAllowsSymlinkToParentInsideRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inside.txt"), []byte("in"), 0o644); err != nil {
		t.Fatalf("write inside.txt: %v", err)
	}
	if err := os.Symlink("../inside.txt", filepath.Join(dir, "sub", "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("sub/link", true)
	if err != nil {
		t.Fatalf("Resolve(sub/link, true) error = %v", err)
	}
	rel, err := filepath.Rel(root.Path(), got)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Resolve(sub/link, true) = %q, rel %q escapes root", got, rel)
	}
	if rel != "inside.txt" {
		t.Fatalf("Resolve(sub/link, true) rel = %q, want inside.txt", rel)
	}
	got, err = root.Resolve("sub/link", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(sub/link, false) = %q, %v; want error", got, err)
	}
}

func TestRootResolveCleanRejectedPathDoesNotOpenOutsideFile(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	outside := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("../secret.txt", false)
	if err != ErrPath || got != "" {
		t.Fatalf("Resolve(../secret.txt) = %q, %v; want empty, ErrPath", got, err)
	}
}

func TestRootResolveAllowsMissingFinalElement(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("sub/new.txt", false)
	if err != nil {
		t.Fatalf("Resolve(sub/new.txt) error = %v", err)
	}
	rel, err := filepath.Rel(root.Path(), got)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Resolve(sub/new.txt) = %q, rel %q escapes root", got, rel)
	}
	if rel != filepath.Join("sub", "new.txt") {
		t.Fatalf("Resolve(sub/new.txt) rel = %q, want sub/new.txt", rel)
	}
	got, err = root.Resolve("missing/new.txt", false)
	if err == nil || got != "" {
		t.Fatalf("Resolve(missing/new.txt) = %q, %v; want error", got, err)
	}
}

func TestRootResolveFollowsIntermediateDirectorySymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "real"), 0o755); err != nil {
		t.Fatalf("mkdir real: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real", "file.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "sub")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("sub/file.txt", false)
	if err != nil {
		t.Fatalf("Resolve(sub/file.txt) error = %v", err)
	}
	rel, err := filepath.Rel(root.Path(), got)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("Resolve(sub/file.txt) = %q, rel %q escapes root", got, rel)
	}
	if rel != filepath.Join("real", "file.txt") {
		t.Fatalf("Resolve(sub/file.txt) rel = %q, want real/file.txt", rel)
	}
}

func TestRootResolveRejectsSymlinkLoop(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("loop", filepath.Join(dir, "loop")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("loop", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(loop, true) = %q, %v; want error", got, err)
	}
}

func TestRootResolveFIFODoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	const name = "pipe"
	if err := unix.Mkfifo(filepath.Join(dir, name), 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		p, err := root.Resolve(name, false)
		ch <- result{p, err}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			if strings.Contains(res.err.Error(), root.Path()) {
				t.Fatalf("Resolve(FIFO) error %q contains root %q", res.err, root.Path())
			}
			t.Fatalf("Resolve(FIFO) error = %v", res.err)
		}
		if res.path == "" {
			t.Fatalf("Resolve(FIFO) returned an empty path")
		}
	case <-time.After(time.Second):
		t.Fatalf("Resolve(FIFO) blocked")
	}
}

func TestRootResolveModeZero(t *testing.T) {
	dir := t.TempDir()
	const name = "locked"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Skip("cannot chmod 0")
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve(name, false)
	if err != nil {
		if strings.Contains(err.Error(), root.Path()) || strings.Contains(err.Error(), dir) {
			t.Fatalf("Resolve(mode 0) error %q contains the root", err)
		}
		t.Fatalf("Resolve(mode 0) = %q, %v; want the path", got, err)
	}
	rel, relErr := filepath.Rel(root.Path(), got)
	if relErr != nil {
		t.Fatalf("Rel: %v", relErr)
	}
	if rel != name {
		t.Fatalf("Resolve(mode 0) rel = %q, want %s", rel, name)
	}
}

func TestRootResolveSymlinkEscapeErrorHidesRoot(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	outside := filepath.Join(parent, "secret")
	if err := os.WriteFile(outside, []byte("nope"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	if err := os.Symlink("../secret", filepath.Join(dir, "escape")); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}
	if err := os.Symlink("missing-target", filepath.Join(dir, "dangling")); err != nil {
		t.Fatalf("symlink dangling: %v", err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := root.Resolve("escape", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(escape, true) = %q, %v; want error", got, err)
	}
	if !errors.Is(err, ErrPath) {
		t.Fatalf("Resolve(escape) error = %v, want ErrPath", err)
	}
	if strings.Contains(err.Error(), root.Path()) {
		t.Fatalf("Resolve(escape) error %q contains root %q", err, root.Path())
	}
	got, err = root.Resolve("dangling", true)
	if err == nil || got != "" {
		t.Fatalf("Resolve(dangling, true) = %q, %v; want error", got, err)
	}
	if strings.Contains(err.Error(), root.Path()) {
		t.Fatalf("Resolve(dangling) error %q contains root %q", err, root.Path())
	}
}
