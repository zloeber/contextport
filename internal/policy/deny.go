package policy

import (
	"path"
	"strings"
)

// MandatoryDeny reports whether rel is denied regardless of gitignore or operator rules.
// rel is a cleaned relative path. Matching is case-insensitive.
func MandatoryDeny(rel string) bool {
	rel = strings.ToLower(rel)
	base := path.Base(rel)
	if deniedBasename(base) || deniedExtension(path.Ext(base)) {
		return true
	}
	for _, seg := range strings.Split(rel, "/") {
		if deniedSegment(seg) {
			return true
		}
	}
	return false
}

func deniedSegment(seg string) bool {
	switch seg {
	case ".git", ".ssh", ".aws", ".azure", ".kube", ".gnupg", ".password-store", ".docker", "secrets",
		"node_modules", ".venv", "venv", "__pycache__",
		".cache", ".npm", ".pnpm", ".yarn", ".next", ".turbo", ".tox",
		".mypy_cache", ".pytest_cache", ".ruff_cache",
		"dist", "build", "target", "tmp", ".tmp", "coverage", ".contextport":
		return true
	default:
		return false
	}
}

func deniedBasename(base string) bool {
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}
	switch base {
	case ".npmrc", ".pypirc", ".netrc", ".gitsecrets.lock",
		"credentials", "credentials.json", "credentials.yml", "credentials.yaml",
		"kubeconfig", "terraform.tfvars", "secretfile.yml", "contextport.db",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	default:
		return false
	}
}

func deniedExtension(ext string) bool {
	switch ext {
	case ".pem", ".key", ".p12", ".pfx", ".p8", ".kdbx":
		return true
	default:
		return false
	}
}

// BinaryPath reports whether rel has a binary extension.
// The list matches internal/secretscan hasBinaryExtension.
func BinaryPath(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".7z", ".a", ".avi", ".bin", ".bmp", ".bz2", ".class", ".dll", ".dylib",
		".eot", ".exe", ".gif", ".gz", ".ico", ".jar", ".jpeg", ".jpg", ".mov",
		".mp3", ".mp4", ".o", ".otf", ".pdf", ".png", ".pyc", ".pyo", ".so",
		".tar", ".ttf", ".wasm", ".webp", ".woff", ".woff2", ".xz", ".zip":
		return true
	default:
		return false
	}
}
