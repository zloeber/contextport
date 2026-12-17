package policy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const maxSymlinks = 40

// Root is a workspace directory after symlink resolution of the root itself.
type Root struct {
	path string
}

// Open resolves dir with filepath.Abs and filepath.EvalSymlinks and requires a directory.
func Open(dir string) (*Root, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	return &Root{path: resolved}, nil
}

// Path returns the symlink-resolved absolute root.
// Callers must not put this value in an API response.
func (r *Root) Path() string {
	return r.path
}

// Resolve returns the absolute path for rel inside the root.
// Clean runs before any filesystem join. A missing final element is allowed
// when every existing ancestor stayed inside the root. followFinal reports
// whether a symlink in the final element may be followed.
func (r *Root) Resolve(rel string, followFinal bool) (string, error) {
	cleaned, err := Clean(rel)
	if err != nil {
		return "", err
	}

	parts := strings.Split(cleaned, "/")
	current := r.path
	symlinks := 0
	// A missing final element of the requested path may be created.
	// A symlink's own target must exist; following it does not invent a file.
	missingOK := true
	for i := 0; i < len(parts); {
		elem := parts[i]
		if elem == "" || elem == "." {
			i++
			continue
		}
		next := filepath.Join(current, elem)
		info, err := os.Lstat(next)
		last := i == len(parts)-1
		if err != nil {
			if os.IsNotExist(err) && last && missingOK {
				if err := staysInside(r.path, next); err != nil {
					return "", err
				}
				return next, nil
			}
			return "", withoutPath(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if last && !followFinal {
				return "", ErrPath
			}
			if last {
				missingOK = false
			}
			symlinks++
			if symlinks > maxSymlinks {
				return "", ErrPath
			}
			target, err := os.Readlink(next)
			if err != nil {
				return "", withoutPath(err)
			}
			resolved := target
			if !filepath.IsAbs(target) {
				resolved = filepath.Join(current, target)
			}
			resolved = filepath.Clean(resolved)
			if err := staysInside(r.path, resolved); err != nil {
				return "", err
			}
			relResolved, err := filepath.Rel(r.path, resolved)
			if err != nil {
				return "", ErrPath
			}
			rest := make([]string, 0)
			if relResolved != "." {
				rest = strings.Split(relResolved, string(filepath.Separator))
			}
			if !last {
				rest = append(rest, parts[i+1:]...)
			}
			if len(rest) == 0 {
				return r.path, nil
			}
			// Walk the resolved path from the root so nested symlinks are checked,
			// then continue with whatever remains of the original path.
			parts = rest
			i = 0
			current = r.path
			continue
		}
		if err := staysInside(r.path, next); err != nil {
			return "", err
		}
		if !last && !info.IsDir() {
			return "", errors.New("not a directory")
		}
		current = next
		i++
	}

	if !followFinal {
		if err := openNoFollow(current); err != nil {
			return "", withoutPath(err)
		}
	}
	return current, nil
}

// staysInside reports whether candidate is the root or a descendant of it.
// Rejection uses filepath.Rel, never a prefix check on the absolute path.
func staysInside(root, candidate string) error {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return ErrPath
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ErrPath
	}
	return nil
}

// openNoFollow proves the final element exists and is not a symlink.
// O_NONBLOCK keeps a FIFO from blocking. O_CLOEXEC drops the descriptor at exec.
// ELOOP means the final element is a symlink. EACCES still proves it is not one,
// and the failed open leaves no descriptor to close.
func openNoFollow(path string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ELOOP) {
		return ErrPath
	}
	if errors.Is(err, unix.EACCES) {
		return nil
	}
	if err != nil {
		return err
	}
	return unix.Close(fd)
}

// withoutPath keeps filesystem errors from carrying the absolute root.
// Containment and symlink failures already return ErrPath.
func withoutPath(err error) error {
	if err == nil || errors.Is(err, ErrPath) {
		return err
	}
	return fmt.Errorf("resolve path: %w", ErrPath)
}
