package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestHealthEndpoint(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["status"] != "ok" || payload["version"] != "test" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestReadyRequiresStore(t *testing.T) {
	handler := NewHandler(config.Default(), slog.Default(), "test", Dependencies{})
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestRedactCapabilityPath(t *testing.T) {
	if got := redactPath("/s/super-secret/api/blob"); got != "/s/:token/api/blob" {
		t.Fatalf("redacted = %s", got)
	}
	if got := redactPath("/healthz"); got != "/healthz" {
		t.Fatalf("redacted = %s", got)
	}
}

func newTestHandler(t *testing.T, cfg config.Config) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg.Demo = true
	hub := publish.New(st, github.NewDemo(), secretscan.New(secretscan.Options{ScanContent: true}), true)
	return NewHandler(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{
		Store:    st,
		Hub:      hub,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
}

func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	const key = `name="csrf" value="`
	i := strings.Index(body, key)
	if i < 0 {
		t.Fatalf("csrf not found in %s", body)
	}
	rest := body[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		t.Fatal("csrf value not terminated")
	}
	return rest[:j]
}
