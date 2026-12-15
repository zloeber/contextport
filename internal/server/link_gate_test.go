package server

import (
	"io"
	"log/slog"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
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

func TestLinkGateRejectsOverlap(t *testing.T) {
	var gate linkGate
	if !gate.begin("repo-1") {
		t.Fatal("first begin")
	}
	if gate.begin("repo-1") {
		t.Fatal("overlap accepted")
	}
	if !gate.begin("repo-2") {
		t.Fatal("other repository blocked")
	}
	gate.end("repo-1")
	if !gate.begin("repo-1") {
		t.Fatal("begin after end")
	}
}

func TestCreateLinkRejectsWhileBusy(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := newBaseHandler(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{
		Store:    st,
		Hub:      publish.New(st, github.NewDemo(), secretscan.New(secretscan.Options{ScanContent: true}), true),
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
	srv := httptest.NewServer(h.operatorHandler())
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	body := get(t, client, srv.URL+"/")
	postForm(t, client, srv.URL+"/repos", url.Values{
		"csrf":       {csrfFrom(t, body)},
		"repository": {"contextport/handbook"},
		"branch":     {"main"},
		"deny":       {publish.DefaultDeny},
	})
	dash := get(t, client, srv.URL+"/")
	if !strings.Contains(dash, `data-once="link"`) {
		t.Fatal("create link form is not marked single-submit")
	}
	repoID := repositoryID(t, dash)
	if !h.links.begin(repoID) {
		t.Fatal("could not mark repository busy")
	}
	busy := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, dash)},
		"repository_id": {repoID},
		"ttl":           {"1h"},
	})
	if !strings.Contains(busy, linkBusyMessage) {
		t.Fatalf("expected busy rejection, got %s", busy)
	}
	pubs, err := st.ListPublications(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(pubs) != 0 {
		t.Fatalf("busy request created %d publications", len(pubs))
	}
	h.links.end(repoID)
	created := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, busy)},
		"repository_id": {repoID},
		"ttl":           {"1h"},
	})
	if !strings.Contains(created, "Link created") {
		t.Fatalf("expected a link after the gate cleared, got %s", created)
	}
}
