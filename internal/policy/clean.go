// Package policy decides whether a relative workspace path may be read or written.
package policy

import (
	"path"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Clean returns a slash-separated, NFC, relative path.
// It rejects NUL, backslash, any percent sign (so %2e, %2f, and %5c cannot
// survive in any case), a ".." segment, and an empty result. "." segments collapse.
func Clean(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsRune(raw, 0) || strings.Contains(raw, `\`) {
		return "", ErrPath
	}
	if strings.Contains(raw, "%") {
		return "", ErrPath
	}
	raw = strings.TrimLeft(raw, "/")
	raw = norm.NFC.String(raw)
	if hasDotDot(raw) {
		return "", ErrPath
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", ErrPath
	}
	if strings.ContainsRune(cleaned, 0) || strings.Contains(cleaned, `\`) || strings.Contains(cleaned, "%") || hasDotDot(cleaned) {
		return "", ErrPath
	}
	return cleaned, nil
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
