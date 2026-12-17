package integration

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/server"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestLivenessAndReadiness(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	cfg := config.Default()
	cfg.Demo = true
	cfg.Server.ListenAddr = ln.Addr().String()
	handler := server.NewHandler(cfg, slog.Default(), "test", server.Dependencies{
		Store:    st,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
	ts := httptest.NewUnstartedServer(handler)
	ts.Listener = ln
	ts.Start()
	defer ts.Close()

	for _, endpoint := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get(ts.URL + endpoint)
		if err != nil {
			t.Fatalf("GET %s failed: %v", endpoint, err)
		}
		func() {
			defer func() {
				if err := resp.Body.Close(); err != nil {
					t.Fatalf("close body %s: %v", endpoint, err)
				}
			}()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s status = %d, want %d", endpoint, resp.StatusCode, http.StatusOK)
			}
			if _, err := io.ReadAll(resp.Body); err != nil {
				t.Fatalf("read body %s: %v", endpoint, err)
			}
		}()
	}
}
