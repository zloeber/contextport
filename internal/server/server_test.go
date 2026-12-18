package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestHealthEndpoint(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	req := newOperatorRequest(http.MethodGet, "/api/v1/health", nil)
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
	req := newOperatorRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestOperatorRejectsReboundHost(t *testing.T) {
	cfg := config.Default()
	operator := newTestHandler(t, cfg)
	guest := NewGuestHandler(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{})

	bad := newOperatorRequest(http.MethodGet, "/healthz", nil)
	bad.Host = "rebound.example"
	rec := httptest.NewRecorder()
	operator.ServeHTTP(rec, bad)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("rebound host status = %d", rec.Code)
	}

	wrongPort := newOperatorRequest(http.MethodGet, "/healthz", nil)
	wrongPort.Host = "127.0.0.1:9090"
	rec = httptest.NewRecorder()
	operator.ServeHTTP(rec, wrongPort)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong port status = %d", rec.Code)
	}

	origin := newOperatorRequest(http.MethodPost, "/logout", strings.NewReader("csrf=x"))
	origin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	origin.Header.Set("Origin", "http://rebound.example")
	rec = httptest.NewRecorder()
	operator.ServeHTTP(rec, origin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d body = %s", rec.Code, rec.Body.String())
	}

	sameMachine := newOperatorRequest(http.MethodPost, "/logout", strings.NewReader(""))
	rec = httptest.NewRecorder()
	operator.ServeHTTP(rec, sameMachine)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("missing origin was rejected")
	}

	for _, origin := range []string{"https://127.0.0.1:8080", "https://localhost:8080"} {
		secure := newOperatorRequest(http.MethodPost, "/logout", strings.NewReader(""))
		secure.Header.Set("Origin", origin)
		secure.Header.Set("Sec-Fetch-Site", "same-origin")
		rec = httptest.NewRecorder()
		operator.ServeHTTP(rec, secure)
		if rec.Code == http.StatusForbidden {
			t.Fatalf("origin %s was rejected", origin)
		}
	}

	cross := newOperatorRequest(http.MethodPost, "/logout", strings.NewReader(""))
	cross.Header.Set("Origin", "https://contextport.example")
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	operator.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site origin status = %d", rec.Code)
	}

	guestStatic := httptest.NewRequest(http.MethodGet, "/static/favicon.svg", nil)
	guestStatic.Host = "tunnel.example.com"
	rec = httptest.NewRecorder()
	guest.ServeHTTP(rec, guestStatic)
	if rec.Code != http.StatusOK {
		t.Fatalf("guest static status = %d", rec.Code)
	}
	guestAPI := httptest.NewRequest(http.MethodGet, "/api/v1/workspace", nil)
	guestAPI.Host = "tunnel.example.com"
	rec = httptest.NewRecorder()
	guest.ServeHTTP(rec, guestAPI)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("guest mux applied the operator host check")
	}
}

func TestOperatorAcceptsLoopbackHostAliases(t *testing.T) {
	cfg := config.Default()
	operator := newTestHandler(t, cfg)
	for _, host := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		req := newOperatorRequest(http.MethodGet, "/healthz", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		operator.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("host %s status = %d", host, rec.Code)
		}
	}
	pub := newOperatorRequest(http.MethodGet, "/healthz", nil)
	pub.Host = "public.example:8080"
	rec := httptest.NewRecorder()
	operator.ServeHTTP(rec, pub)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("public host status = %d", rec.Code)
	}

	openCfg := config.Default()
	openCfg.Server.ListenAddr = "0.0.0.0:8080"
	open := newTestHandler(t, openCfg)
	openPublic := newOperatorRequest(http.MethodGet, "/healthz", nil)
	openPublic.Host = "public.example:8080"
	rec = httptest.NewRecorder()
	open.ServeHTTP(rec, openPublic)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wildcard without a token accepted %d", rec.Code)
	}
	openLoop := newOperatorRequest(http.MethodGet, "/healthz", nil)
	openLoop.Host = "localhost:8080"
	rec = httptest.NewRecorder()
	open.ServeHTTP(rec, openLoop)
	if rec.Code != http.StatusOK {
		t.Fatalf("wildcard loopback status = %d", rec.Code)
	}

	tokenCfg := config.Default()
	tokenCfg.Server.ListenAddr = "0.0.0.0:8080"
	tokenCfg.OperatorToken = "desk-token"
	guarded := newTestHandler(t, tokenCfg)
	allowed := newOperatorRequest(http.MethodGet, "/healthz", nil)
	allowed.Host = "public.example:8080"
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, allowed)
	if rec.Code != http.StatusOK {
		t.Fatalf("wildcard with a token status = %d", rec.Code)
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
	return NewHandler(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{
		Store:    st,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
}

func newOperatorRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = "127.0.0.1:8080"
	return req
}

func listenLoopback(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	return ln
}

func serveOn(t *testing.T, ln net.Listener, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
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
