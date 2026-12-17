package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/tunnel"
)

type stubTunnel struct {
	url  string
	done chan struct{}
	once sync.Once
}

func (s *stubTunnel) URL() string           { return s.url }
func (s *stubTunnel) Done() <-chan struct{} { return s.done }
func (s *stubTunnel) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

func TestGuestListenerIsGuestOnly(t *testing.T) {
	handler := NewGuestHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{})
	staticReq := httptest.NewRequest(http.MethodGet, "/static/favicon.svg", nil)
	staticRec := httptest.NewRecorder()
	handler.ServeHTTP(staticRec, staticReq)
	if staticRec.Code != http.StatusOK {
		t.Fatalf("static status = %d", staticRec.Code)
	}
	for _, path := range []string{"/", "/healthz"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d", path, rec.Code)
		}
	}
	postRepos := httptest.NewRequest(http.MethodPost, "/repos", nil)
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postRepos)
	if postRec.Code != http.StatusNotFound {
		t.Fatalf("POST /repos status = %d", postRec.Code)
	}
	postGuest := httptest.NewRequest(http.MethodPost, "/s/token/", nil)
	guestRec := httptest.NewRecorder()
	handler.ServeHTTP(guestRec, postGuest)
	if guestRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST guest status = %d", guestRec.Code)
	}
	postBrowse := httptest.NewRequest(http.MethodPost, "/s/token/browse", nil)
	browseRec := httptest.NewRecorder()
	handler.ServeHTTP(browseRec, postBrowse)
	if browseRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST browse status = %d", browseRec.Code)
	}
}

func TestTunnelRoutesWithoutControllerAreNotFound(t *testing.T) {
	cfg := config.Default()
	cfg.Tunnel.Mode = config.TunnelQuick
	handler := newTunnelHandler(t, cfg, nil)
	req := httptest.NewRequest(http.MethodPost, "/tunnel/start", strings.NewReader("csrf=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestTunnelOffHidesControls(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	req := httptest.NewRequest(http.MethodPost, "/tunnel/start", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("start status = %d", rec.Code)
	}
	page := httptest.NewRequest(http.MethodGet, "/", nil)
	pageRec := httptest.NewRecorder()
	handler.ServeHTTP(pageRec, page)
	if strings.Contains(pageRec.Body.String(), "Tunnel") {
		t.Fatalf("off dashboard showed tunnel controls: %s", pageRec.Body.String())
	}
}

func TestRevealUsesTunnelOrigin(t *testing.T) {
	cfg := config.Default()
	cfg.Tunnel.Mode = config.TunnelQuick
	cfg.Tunnel.ListenAddr = "127.0.0.1:8081"
	calls := 0
	ctrl := tunnel.NewController(cfg.Tunnel, "http://127.0.0.1:8081", func(context.Context, config.TunnelConfig, string) (tunnel.Tunnel, error) {
		calls++
		return &stubTunnel{url: "https://abc.trycloudflare.com", done: make(chan struct{})}, nil
	})
	if st := ctrl.Start(context.Background()); !st.Running {
		t.Fatalf("start = %#v", st)
	}
	handler := newTunnelHandler(t, cfg, ctrl)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	body := get(t, client, srv.URL+"/")
	if !strings.Contains(body, "https://abc.trycloudflare.com") || !strings.Contains(body, "Stop tunnel") {
		t.Fatalf("dashboard = %s", body)
	}
	postForm(t, client, srv.URL+"/repos", url.Values{
		"csrf":       {csrfFrom(t, body)},
		"repository": {"contextport/handbook"},
		"branch":     {"main"},
		"deny":       {publish.DefaultDeny},
	})
	dash := get(t, client, srv.URL+"/")
	revealed := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, dash)},
		"repository_id": {repositoryID(t, dash)},
		"ttl":           {"1h"},
	})
	link := guestLink(t, revealed)
	if !strings.HasPrefix(link, "https://abc.trycloudflare.com/s/") {
		t.Fatalf("link = %s", link)
	}
	started := calls
	postForm(t, client, srv.URL+"/tunnel/start", url.Values{"csrf": {csrfFrom(t, revealed)}})
	if calls != started {
		t.Fatalf("start while running called opener, calls = %d", calls)
	}

	stoppedPage := postForm(t, client, srv.URL+"/tunnel/stop", url.Values{"csrf": {csrfFrom(t, get(t, client, srv.URL+"/"))}})
	next := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, stoppedPage)},
		"repository_id": {repositoryID(t, stoppedPage)},
		"ttl":           {"1h"},
	})
	local := guestLink(t, next)
	if !strings.HasPrefix(local, srv.URL+"/s/") {
		t.Fatalf("local link = %s", local)
	}
}

func TestTunnelStartReportsMissingBinary(t *testing.T) {
	cfg := config.Default()
	cfg.Tunnel.Mode = config.TunnelQuick
	cfg.Tunnel.ListenAddr = "127.0.0.1:8081"
	ctrl := tunnel.NewController(cfg.Tunnel, "http://127.0.0.1:8081", func(context.Context, config.TunnelConfig, string) (tunnel.Tunnel, error) {
		return nil, errors.New(tunnel.ErrNotInstalled)
	})
	handler := newTunnelHandler(t, cfg, ctrl)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar
	body := get(t, client, srv.URL+"/")
	page := postForm(t, client, srv.URL+"/tunnel/start", url.Values{"csrf": {csrfFrom(t, body)}})
	if !strings.Contains(page, tunnel.ErrNotInstalled) {
		t.Fatalf("dashboard = %s", page)
	}
}

func newTunnelHandler(t *testing.T, cfg config.Config, ctrl *tunnel.Controller) http.Handler {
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
		Tunnel:   ctrl,
	})
}
