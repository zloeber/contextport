package demo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Name is the workspace name for the built-in handbook.
const Name = "contextport/handbook"

type handbookFile struct {
	path    string
	content string
}

// handbookFiles is the sample tree previously served by the GitHub demo client.
func handbookFiles() []handbookFile {
	return []handbookFile{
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
}

// Materialize writes the handbook into a new temporary Git working tree and commits it.
// The returned directory is the workspace root. Errors do not include that path.
func Materialize(ctx context.Context) (string, error) {
	dir, err := os.MkdirTemp("", "contextport-handbook-")
	if err != nil {
		return "", errors.New("demo workspace could not be created")
	}
	if err := writeHandbook(dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", errors.New("demo workspace could not be created")
	}
	if err := commitHandbook(ctx, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", errors.New("demo workspace could not be created")
	}
	return dir, nil
}

func writeHandbook(dir string) error {
	for _, file := range handbookFiles() {
		target := filepath.Join(dir, filepath.FromSlash(file.path))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(file.content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func commitHandbook(ctx context.Context, dir string) error {
	if err := git(ctx, dir, "init", "-b", "main"); err != nil {
		return err
	}
	if err := git(ctx, dir, "add", "--", "README.md", "docs/overview.md", "src/main.go", ".env", "secrets/note.txt"); err != nil {
		return err
	}
	return git(ctx, dir, "-c", "commit.gpgsign=false", "commit", "-m", "handbook")
}

func git(ctx context.Context, dir string, args ...string) error {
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
	cmd.Dir = dir
	cmd.Env = gitEnv()
	if err := cmd.Run(); err != nil {
		return errors.New("git failed")
	}
	return nil
}

func gitEnv() []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=ContextPort",
		"GIT_AUTHOR_EMAIL=dev@localhost",
		"GIT_COMMITTER_NAME=ContextPort",
		"GIT_COMMITTER_EMAIL=dev@localhost",
	)
}
