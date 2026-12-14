package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
)

const (
	DemoOwner = "contextport"
	DemoName  = "handbook"
)

type demoFile struct {
	path    string
	content string
}

// Demo is a fixed handbook used when CONTEXTPORT_DEMO is set.
type Demo struct {
	files []demoFile
	bySHA map[string]demoFile
	tree  *Tree
}

// NewDemo returns the sample repository source.
func NewDemo() *Demo {
	files := []demoFile{
		{
			path: "README.md",
			content: "# ContextPort handbook\n\n" +
				"Publish a read-only view of a repository. The link expires, and revocation is immediate.\n\n" +
				"This sample is built into the binary so the dashboard and guest browser can be tried without a GitHub token.\n",
		},
		{
			path: "docs/overview.md",
			content: "# How a publication works\n\n" +
				"1. The operator chooses a repository, branch, and path rules.\n" +
				"2. ContextPort scans visible paths before it creates a link.\n" +
				"3. A guest opens `/s/{capability}/` and can read only the files that passed the rules.\n\n" +
				"Deny rules win over allow rules. The capability itself is stored as a hash.\n",
		},
		{
			path:    "src/main.go",
			content: "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"publish knowledge, not infrastructure\")\n}\n",
		},
		{
			path:    ".env",
			content: "TOKEN=ghp_exampleplaceholder\n",
		},
		{
			path:    "secrets/note.txt",
			content: "password=placeholder\n",
		},
	}

	d := &Demo{files: files, bySHA: map[string]demoFile{}}
	entries := make([]TreeEntry, 0, len(files))
	dirs := map[string]struct{}{}
	for _, file := range files {
		sum := sha256.Sum256([]byte(file.content))
		sha := hex.EncodeToString(sum[:])[:40]
		d.bySHA[sha] = file
		entries = append(entries, TreeEntry{
			Path: file.path,
			Mode: "100644",
			Type: "blob",
			SHA:  sha,
			Size: len(file.content),
		})
		for dir := path.Dir(file.path); dir != "." && dir != "/"; dir = path.Dir(dir) {
			dirs[dir] = struct{}{}
		}
	}
	for dir := range dirs {
		entries = append(entries, TreeEntry{Path: dir, Mode: "040000", Type: "tree"})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	d.tree = &Tree{SHA: "demo", Tree: entries}
	return d
}

func (d *Demo) ValidateToken(context.Context) error { return nil }

func (d *Demo) GetRepo(_ context.Context, owner, repo string) (*RepoInfo, error) {
	if owner != DemoOwner || repo != DemoName {
		return nil, fmt.Errorf("demo mode only includes %s/%s", DemoOwner, DemoName)
	}
	return &RepoInfo{
		FullName:      DemoOwner + "/" + DemoName,
		DefaultBranch: "main",
		Private:       true,
		Description:   "Sample handbook shipped with ContextPort",
	}, nil
}

func (d *Demo) GetTree(_ context.Context, owner, repo, ref string) (*Tree, error) {
	if _, err := d.GetRepo(context.Background(), owner, repo); err != nil {
		return nil, err
	}
	if ref != "main" && ref != "demo" {
		return nil, fmt.Errorf("branch/ref %q not found in %s/%s", ref, owner, repo)
	}
	cloned := *d.tree
	cloned.Tree = append([]TreeEntry(nil), d.tree.Tree...)
	return &cloned, nil
}

func (d *Demo) GetBlob(_ context.Context, owner, repo, sha string) ([]byte, error) {
	if _, err := d.GetRepo(context.Background(), owner, repo); err != nil {
		return nil, err
	}
	file, ok := d.bySHA[sha]
	if !ok {
		return nil, fmt.Errorf("blob %s not found", sha)
	}
	return []byte(file.content), nil
}

func (d *Demo) GetCommits(_ context.Context, owner, repo, branch string) ([]CommitInfo, error) {
	if _, err := d.GetRepo(context.Background(), owner, repo); err != nil {
		return nil, err
	}
	if branch != "main" {
		return nil, fmt.Errorf("branch/ref %q not found in %s/%s", branch, owner, repo)
	}
	var first CommitInfo
	first.SHA = "c0ffee1"
	first.Commit.Message = "Document the publication flow"
	first.Commit.Author.Name = "ContextPort"
	first.Commit.Author.Date = "2026-12-13T18:00:00Z"
	var second CommitInfo
	second.SHA = "decaf00"
	second.Commit.Message = "Add the sample handbook"
	second.Commit.Author.Name = "ContextPort"
	second.Commit.Author.Date = "2026-12-13T17:00:00Z"
	return []CommitInfo{first, second}, nil
}
