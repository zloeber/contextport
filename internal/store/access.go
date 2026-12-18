package store

import (
	"fmt"
	"strings"

	"github.com/zloeber/contextport/internal/policy"
)

// NormalizePermissions returns the stored permission list and the legacy scope.
// apply is the highest legacy scope, then propose, then read. An empty list is rejected.
func NormalizePermissions(names []string) (stored, scope string, err error) {
	if len(names) == 0 {
		return "", "", fmt.Errorf("choose at least one permission")
	}
	set := map[string]struct{}{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		switch name {
		case "read", "propose", "inspect_proposals", "apply":
			set[name] = struct{}{}
		default:
			return "", "", fmt.Errorf("unknown permission")
		}
	}
	order := []string{"read", "propose", "inspect_proposals", "apply"}
	kept := make([]string, 0, len(set))
	for _, name := range order {
		if _, ok := set[name]; ok {
			kept = append(kept, name)
		}
	}
	stored = strings.Join(kept, ",")
	scope = "read"
	if _, ok := set["apply"]; ok {
		scope = "apply"
	} else if _, ok := set["propose"]; ok {
		scope = "propose"
	}
	return stored, scope, nil
}

// NormalizePrefixes cleans endpoint path restrictions. An empty list means the
// whole workspace, still subject to the workspace policy.
func NormalizePrefixes(raw []string) (string, error) {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.HasPrefix(item, "/") || strings.Contains(item, `\`) {
			return "", fmt.Errorf("invalid path restriction")
		}
		cleaned, err := policy.Clean(item)
		if err != nil {
			return "", fmt.Errorf("invalid path restriction")
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return strings.Join(out, ","), nil
}

func (c Capability) names() []string {
	if strings.TrimSpace(c.Permissions) == "" {
		switch c.Scope {
		case "apply":
			return []string{"read", "propose", "inspect_proposals", "apply"}
		case "propose":
			return []string{"read", "propose", "inspect_proposals"}
		default:
			return []string{"read"}
		}
	}
	var out []string
	for _, name := range strings.Split(c.Permissions, ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

// PermissionList is the effective permission set. Empty stored permissions
// follow the legacy scope so existing links keep their current access.
func (c Capability) PermissionList() []string { return c.names() }

// Allows reports whether the capability has one named permission.
func (c Capability) Allows(name string) bool {
	for _, item := range c.names() {
		if item == name {
			return true
		}
	}
	return false
}

func (c Capability) prefixList() []string {
	if strings.TrimSpace(c.PathPrefixes) == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(c.PathPrefixes, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

// PrefixList is the endpoint path allow-list. Nil means the whole workspace.
func (c Capability) PrefixList() []string { return c.prefixList() }

// AllowsPath reports whether a cleaned relative file path is inside this
// endpoint's restrictions. Empty restrictions allow every relative path.
// They do not lift workspace deny rules.
func (c Capability) AllowsPath(rel string) bool {
	return c.Shows(rel, false)
}

// Shows reports whether a tree entry is visible under the endpoint restrictions.
// A directory is visible when it contains an allowed path.
func (c Capability) Shows(rel string, isDir bool) bool {
	prefixes := c.prefixList()
	if len(prefixes) == 0 {
		return true
	}
	for _, prefix := range prefixes {
		if rel == prefix || strings.HasPrefix(rel, prefix+"/") {
			return true
		}
		if isDir && strings.HasPrefix(prefix, rel+"/") {
			return true
		}
	}
	return false
}
