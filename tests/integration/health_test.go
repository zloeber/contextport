package integration

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/server"
)

func TestLivenessAndReadiness(t *testing.T) {
	h := server.NewHandler(config.Default(), slog.Default(), "test")
	ts := httptest.NewServer(h)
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
