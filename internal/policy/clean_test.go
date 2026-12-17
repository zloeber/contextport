package policy

import (
	"strings"
	"testing"
)

func TestCleanCollapsesDotAndEmptySegments(t *testing.T) {
	got, err := Clean("foo/./bar")
	if err != nil {
		t.Fatalf("Clean(foo/./bar) error = %v", err)
	}
	if got != "foo/bar" {
		t.Fatalf("Clean(foo/./bar) = %q, want foo/bar", got)
	}

	got, err = Clean("foo//bar")
	if err != nil {
		t.Fatalf("Clean(foo//bar) error = %v", err)
	}
	if got != "foo/bar" {
		t.Fatalf("Clean(foo//bar) = %q, want foo/bar", got)
	}

	got, err = Clean("  README.md  ")
	if err != nil {
		t.Fatalf("Clean(README.md) error = %v", err)
	}
	if got != "README.md" {
		t.Fatalf("Clean(README.md) = %q, want README.md", got)
	}

	got, err = Clean("/foo/bar")
	if err != nil {
		t.Fatalf("Clean(/foo/bar) error = %v", err)
	}
	if got != "foo/bar" {
		t.Fatalf("Clean(/foo/bar) = %q, want foo/bar", got)
	}

	got, err = Clean("dir/./file")
	if err != nil {
		t.Fatalf("Clean(dir/./file) error = %v", err)
	}
	if got != "dir/file" {
		t.Fatalf("Clean(dir/./file) = %q, want dir/file", got)
	}
}

func TestCleanNormalizesNFC(t *testing.T) {
	got, err := Clean("caf\u0065\u0301")
	if err != nil {
		t.Fatalf("Clean(decomposed) error = %v", err)
	}
	if got != "caf\u00e9" {
		t.Fatalf("Clean(decomposed) = %q, want NFC", got)
	}
}

func TestCleanRejectsParentSegments(t *testing.T) {
	got, err := Clean("foo/../bar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(foo/../bar) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("..")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(..) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("../.git/config")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(../.git/config) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo/../../etc/passwd")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(foo/../../etc/passwd) = %q, %v; want empty, ErrPath", got, err)
	}
}

func TestCleanRejectsEmpty(t *testing.T) {
	got, err := Clean("")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(empty) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("   ")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(spaces) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean(".")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(.) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("/")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(/) = %q, %v; want empty, ErrPath", got, err)
	}
}

func TestCleanRejectsNULAndBackslash(t *testing.T) {
	got, err := Clean("foo\x00bar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(NUL) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo\\bar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(backslash) = %q, %v; want empty, ErrPath", got, err)
	}
}

func TestCleanRejectsEncodedSeparators(t *testing.T) {
	got, err := Clean("%2e%2e/secret")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%2e%%2e/secret) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("%2E%2E/secret")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%2E) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo%2fbar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%2f) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo%2Fbar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%2F) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo%5cbar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%5c) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("foo%5Cbar")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(%%5C) = %q, %v; want empty, ErrPath", got, err)
	}

	got, err = Clean("100%done")
	if err != ErrPath || got != "" {
		t.Fatalf("Clean(percent) = %q, %v; want empty, ErrPath", got, err)
	}
}

func FuzzClean(f *testing.F) {
	f.Add("README.md")
	f.Add("..")
	f.Add("../.git/config")
	f.Add("%2e%2e/secret")
	f.Add(".env")
	f.Add("foo/../../etc/passwd")
	f.Add("foo\\bar")
	f.Add("has\x00nul")
	f.Add(".git")
	f.Add("dir/./file")

	f.Fuzz(func(t *testing.T, raw string) {
		cleaned, err := Clean(raw)
		if err != nil {
			if err != ErrPath {
				t.Fatalf("Clean error = %v, want ErrPath", err)
			}
			return
		}
		if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "../") {
			t.Fatalf("Clean(%q) = %q, want a relative path", raw, cleaned)
		}
		if strings.Contains(cleaned, "\\") || strings.ContainsRune(cleaned, 0) || strings.Contains(cleaned, "%") {
			t.Fatalf("Clean(%q) = %q, contains a rejected character", raw, cleaned)
		}
		for _, seg := range strings.Split(cleaned, "/") {
			if seg == ".." {
				t.Fatalf("Clean(%q) = %q, contains a .. segment", raw, cleaned)
			}
		}
	})
}
