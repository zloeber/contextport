package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/tunnel"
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
