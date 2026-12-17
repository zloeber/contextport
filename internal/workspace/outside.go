package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrDataInside is returned when staged bytes would live inside the workspace.
// The text does not include either absolute path.
var ErrDataInside = errors.New("data directory must be outside the workspace")

// DataOutside reports whether the symlink-resolved data directory and database
// path are outside the symlink-resolved workspace root.
func DataOutside(root, dataDir, databasePath string) error {
	resolvedRoot, err := resolvePath(root)
	if err != nil {
		return ErrDataInside
	}
	resolvedData, err := resolvePath(dataDir)
	if err != nil {
		return ErrDataInside
	}
	resolvedDB, err := resolvePath(databasePath)
	if err != nil {
		return ErrDataInside
	}
	if pathInside(resolvedRoot, resolvedData) || pathInside(resolvedRoot, resolvedDB) {
		return ErrDataInside
	}
	return nil
}

func resolvePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return evalExisting(abs)
}

func evalExisting(path string) (string, error) {
	cleaned := filepath.Clean(path)
	var pending []string
	current := cleaned
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(pending) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, pending[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		pending = append(pending, filepath.Base(current))
		current = parent
	}
}

func pathInside(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
