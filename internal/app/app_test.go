package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/tunnel"
)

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
