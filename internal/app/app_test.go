package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/tunnel"
	"github.com/zloeber/contextport/internal/workspace"
)

func TestRegisterWorkspaceReusesRootAndDropsMissingDemo(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	dir := t.TempDir()

	first, err := registerWorkspace(ctx, st, "notes", dir, true, 1048576, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := registerWorkspace(ctx, st, "notes-again", dir, false, 32, "docs/**", ".env", false)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("second registration id = %s, want %s", second.ID, first.ID)
	}
	rows, err := st.ListWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces after reuse = %d", len(rows))
	}

	keptDir := t.TempDir()
	kept, err := st.CreateWorkspace(ctx, "kept", keptDir, true, 1048576, "", "")
	if err != nil {
		t.Fatal(err)
	}
	missingRoot := filepath.Join(t.TempDir(), "removed")
	missing, err := st.CreateWorkspace(ctx, "missing", missingRoot, true, 1048576, "", "")
	if err != nil {
		t.Fatal(err)
	}
	demoDir := t.TempDir()
	if _, err := registerWorkspace(ctx, st, "contextport/handbook", demoDir, true, 1048576, "", "", true); err != nil {
		t.Fatal(err)
	}

	if _, err := st.GetWorkspace(ctx, missing.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing workspace error = %v", err)
	}
	if _, err := st.GetWorkspace(ctx, kept.ID); err != nil {
		t.Fatalf("kept workspace: %v", err)
	}
	if _, err := st.GetWorkspace(ctx, first.ID); err != nil {
		t.Fatalf("reused workspace: %v", err)
	}
	rows, err = st.ListWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("workspaces after demo registration = %d", len(rows))
	}
}

func TestNewRejectsNonGitAndBareWorkspace(t *testing.T) {
	plain := t.TempDir()
	cfg := appTestConfig(t)
	cfg.Workspace = plain
	if _, err := New(cfg, discardLogger(), "test"); err == nil {
		t.Fatalf("non-git workspace was accepted")
	} else if strings.Contains(err.Error(), plain) {
		t.Fatalf("error contains the workspace: %s", err.Error())
	}

	bare := t.TempDir()
	gitCmd(t, bare, "init", "--bare")
	cfg = appTestConfig(t)
	cfg.Workspace = bare
	_, err := New(cfg, discardLogger(), "test")
	if err == nil || !strings.Contains(err.Error(), "bare repository") {
		t.Fatalf("bare err = %v", err)
	}
	if strings.Contains(err.Error(), bare) {
		t.Fatalf("error contains the workspace: %s", err.Error())
	}
}

func TestNewRejectsDataInsideWorkspace(t *testing.T) {
	repo := initAppRepo(t)
	cfg := appTestConfig(t)
	cfg.Workspace = repo
	cfg.Storage.DataDir = filepath.Join(repo, "data")
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	_, err := New(cfg, discardLogger(), "test")
	if !errors.Is(err, workspace.ErrDataInside) {
		t.Fatalf("err = %v", err)
	}
	text := err.Error()
	for _, path := range []string{repo, cfg.Storage.DataDir, cfg.Storage.DatabasePath} {
		if strings.Contains(text, path) {
			t.Fatalf("error %q contains %s", text, path)
		}
	}
	if _, statErr := os.Stat(cfg.Storage.DataDir); !os.IsNotExist(statErr) {
		t.Fatalf("data dir was created inside the workspace: %v", statErr)
	}

	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(repo, "contextport.db")
	_, err = New(cfg, discardLogger(), "test")
	if !errors.Is(err, workspace.ErrDataInside) {
		t.Fatalf("database path err = %v", err)
	}
	if strings.Contains(err.Error(), repo) || strings.Contains(err.Error(), cfg.Storage.DatabasePath) {
		t.Fatalf("error contains a path: %s", err.Error())
	}
}

func TestNewRejectsSymlinkedDataInsideWorkspace(t *testing.T) {
	repo := initAppRepo(t)
	nested := filepath.Join(repo, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(nested, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	cfg := appTestConfig(t)
	cfg.Workspace = repo
	cfg.Storage.DataDir = link
	cfg.Storage.DatabasePath = filepath.Join(link, "contextport.db")
	_, err := New(cfg, discardLogger(), "test")
	if !errors.Is(err, workspace.ErrDataInside) {
		t.Fatalf("err = %v", err)
	}
	text := err.Error()
	for _, path := range []string{repo, nested, link, cfg.Storage.DatabasePath} {
		if strings.Contains(text, path) {
			t.Fatalf("error %q contains %s", text, path)
		}
	}
}

func TestNewAcceptsGitWorkspaceOutsideDataDir(t *testing.T) {
	repo := initAppRepo(t)
	cfg := appTestConfig(t)
	cfg.Workspace = repo
	application, err := New(cfg, discardLogger(), "test")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = application.store.Close() })
}

func appTestConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	return cfg
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func initAppRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write readme: %v", err)
	}
	gitCmd(t, dir, "init", "-b", "main")
	gitCmd(t, dir, "add", "README.md")
	gitCmd(t, dir, "commit", "-m", "init")
	return dir
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	argv := append([]string{"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Dir = dir
	cmd.Env = []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"PATH=" + os.Getenv("PATH"),
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestGuestBindFailureStaysUp(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })

	mainLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mainAddr := mainLn.Addr().String()
	if err := mainLn.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Demo = true
	cfg.Server.ListenAddr = mainAddr
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	cfg.Tunnel.Mode = config.TunnelQuick
	cfg.Tunnel.ListenAddr = held.Addr().String()

	application, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- application.Run(ctx) }()

	deadline := time.Now().Add(3 * time.Second)
	var body string
	for time.Now().Before(deadline) {
		res, getErr := http.Get("http://" + mainAddr + "/")
		if getErr == nil {
			raw, readErr := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if readErr != nil {
				t.Fatal(readErr)
			}
			body = string(raw)
			if strings.Contains(body, tunnel.ErrGuestBind) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(body, tunnel.ErrGuestBind) {
		t.Fatalf("body = %s", body)
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not return")
	}
}
