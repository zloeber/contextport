package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Meta is the read-only Git state of one workspace root.
type Meta struct {
	Branch  string
	Head    string
	Dirty   bool
	Entries []StatusEntry
}

// StatusEntry is one porcelain v1 status record.
// Path is relative to the workspace root. Code is the two-character XY status.
type StatusEntry struct {
	Path string
	Code string
}

// Inspect reads branch, HEAD, and porcelain status for root.
// A bare repository is rejected. root must be the work tree toplevel after
// symlink resolution. Detached HEAD is reported as branch "HEAD".
// Repository hooks and fsmonitor are not run.
func Inspect(ctx context.Context, root string) (Meta, error) {
	inside, err := gitText(ctx, root, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return Meta{}, err
	}
	bare, err := gitText(ctx, root, "rev-parse", "--is-bare-repository")
	if err != nil {
		return Meta{}, err
	}
	if bare == "true" {
		return Meta{}, errors.New("bare repository")
	}
	if inside != "true" {
		return Meta{}, errors.New("not a git work tree")
	}

	top, err := gitText(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return Meta{}, err
	}
	if err := sameResolvedPath(top, root); err != nil {
		return Meta{}, err
	}

	branch, err := gitText(ctx, root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return Meta{}, err
	}
	head, err := gitText(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return Meta{}, err
	}
	status, err := execGit(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=normal")
	if err != nil {
		return Meta{}, err
	}
	entries, err := parsePorcelain(status)
	if err != nil {
		return Meta{}, err
	}
	return Meta{
		Branch:  branch,
		Head:    head,
		Dirty:   len(entries) > 0,
		Entries: entries,
	}, nil
}

// sameResolvedPath returns an error when top and root are not the same
// directory after symlink resolution. The error text contains neither path.
func sameResolvedPath(top, root string) error {
	topResolved, err := filepath.EvalSymlinks(top)
	if err != nil {
		return errors.New("cannot resolve git toplevel")
	}
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return errors.New("cannot resolve workspace root")
	}
	if topResolved != rootResolved {
		return errors.New("workspace root is not the git toplevel")
	}
	return nil
}

func gitText(ctx context.Context, root string, args ...string) (string, error) {
	out, err := execGit(ctx, root, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// execGit runs one locked Git command. The argument list is fixed by the
// caller. root is the process working directory and is never a Git argument.
func execGit(ctx context.Context, root string, args ...string) ([]byte, error) {
	argv := make([]string, 0, 10+len(args))
	argv = append(argv,
		"-c", "core.fsmonitor=",
		"-c", "core.hooksPath=/dev/null",
		"-c", "diff.external=",
		"-c", "core.sshCommand=",
		"-c", "protocol.allow=never",
	)
	argv = append(argv, args...)

	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Dir = root
	cmd.Env = []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_PAGER=cat",
		"PATH=" + os.Getenv("PATH"),
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		subcommand := strings.Join(args, " ")
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("git %s: %w", subcommand, err)
		}
		return nil, fmt.Errorf("git %s failed", subcommand)
	}
	return stdout.Bytes(), nil
}

// parsePorcelain reads `status --porcelain=v1 -z` records.
// A rename or copy is two NUL-terminated paths. -z reverses the short-format
// order, so the first path is the target and the second is the original.
// The stored path is the target, relative to the work tree.
func parsePorcelain(out []byte) ([]StatusEntry, error) {
	var entries []StatusEntry
	for len(out) > 0 {
		if len(out) < 3 || out[2] != ' ' {
			return nil, errors.New("malformed git status")
		}
		code := string(out[:2])
		rest := out[3:]
		path, rest, err := readNUL(rest)
		if err != nil {
			return nil, err
		}
		if code[0] == 'R' || code[0] == 'C' || code[1] == 'R' || code[1] == 'C' {
			if _, rest, err = readNUL(rest); err != nil {
				return nil, err
			}
		}
		if path == "" || filepath.IsAbs(path) {
			return nil, errors.New("git status path is not relative")
		}
		entries = append(entries, StatusEntry{Path: path, Code: code})
		out = rest
	}
	return entries, nil
}

func readNUL(b []byte) (string, []byte, error) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return "", nil, errors.New("malformed git status")
	}
	return string(b[:i]), b[i+1:], nil
}
