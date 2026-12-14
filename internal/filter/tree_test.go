package filter

import (
	"testing"

	"github.com/zloeber/contextport/internal/github"
)

func TestFilterTreeKeepsAncestorsOfVisibleFiles(t *testing.T) {
	policy := mustPolicy(t, "", "secrets/**")
	tree := &github.Tree{Tree: []github.TreeEntry{
		{Path: "docs", Type: "tree"},
		{Path: "docs/overview.md", Type: "blob"},
		{Path: "secrets", Type: "tree"},
		{Path: "secrets/note.txt", Type: "blob"},
	}}

	got := FilterTree(tree, policy)
	seen := map[string]bool{}
	for _, entry := range got.Tree {
		seen[entry.Path] = true
	}
	if !seen["docs"] || !seen["docs/overview.md"] {
		t.Fatalf("visible paths = %#v", seen)
	}
	if seen["secrets"] || seen["secrets/note.txt"] {
		t.Fatalf("denied paths leaked: %#v", seen)
	}
}
