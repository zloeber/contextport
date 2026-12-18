package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/store"
)

func TestGuideTreeFailureAndMissingCapability(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(context.Background(), "acme/widgets", filepath.Join(t.TempDir(), "missing-root"), true, 1048576, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const raw = "capability-token-value"
	sum := sha256.Sum256([]byte(raw))
	now := time.Now()
	if _, err := st.CreateCapability(context.Background(), ws.ID, hex.EncodeToString(sum[:]), raw[:6], "read", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{Store: st})
	rec := httptest.NewRecorder()
	req := newOperatorRequest(http.MethodGet, "/s/"+raw+"/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "repository could not be read") || !strings.Contains(body, "/api/tree") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "This tree is empty.") || strings.Contains(body, "README.md") {
		t.Fatalf("failed guide invented a map: %s", body)
	}
	events, err := st.ListAudit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("audit = %#v", events)
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, newOperatorRequest(http.MethodGet, "/s/missing-token/browse", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("browse status = %d", missing.Code)
	}
	if strings.Contains(missing.Body.String(), "Do not ask for a GitHub token.") {
		t.Fatal("missing capability rendered the guide")
	}
}

func TestReadCapabilityServesLocalGuide(t *testing.T) {
	dir := initGuideRepo(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(context.Background(), "local-handbook", dir, true, 1048576, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const raw = "read-capability-token-value"
	sum := sha256.Sum256([]byte(raw))
	now := time.Now()
	if _, err := st.CreateCapability(context.Background(), ws.ID, hex.EncodeToString(sum[:]), raw[:6], "read", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{Store: st})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, newOperatorRequest(http.MethodGet, "/s/"+raw+"/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "local-handbook") {
		t.Fatalf("guide = %s", rec.Body.String())
	}
	commits := httptest.NewRecorder()
	handler.ServeHTTP(commits, newOperatorRequest(http.MethodGet, "/s/"+raw+"/api/commits", nil))
	if commits.Code != http.StatusNotFound {
		t.Fatalf("commits status = %d", commits.Code)
	}

	for _, scope := range []string{"propose", "apply"} {
		token := scope + "-capability-token-value"
		digest := sha256.Sum256([]byte(token))
		if _, err := st.CreateCapability(context.Background(), ws.ID, hex.EncodeToString(digest[:]), token[:6], scope, now.Add(time.Hour), now); err != nil {
			t.Fatal(err)
		}
		page := httptest.NewRecorder()
		handler.ServeHTTP(page, newOperatorRequest(http.MethodGet, "/s/"+token+"/", nil))
		if page.Code != http.StatusOK {
			t.Fatalf("%s guide status = %d", scope, page.Code)
		}
		guide := page.Body.String()
		if !strings.Contains(guide, "/file?path=") || !strings.Contains(guide, "CONTEXTPORT-FILE") || !strings.Contains(guide, "you may change files") {
			t.Fatalf("%s guide = %s", scope, guide)
		}
		if strings.Contains(guide, "/api/v1/") || strings.Contains(guide, "File browser") || strings.Contains(guide, "Authorization: Bearer") {
			t.Fatalf("%s guide offered an API, the browser, or a header: %s", scope, guide)
		}
		file := httptest.NewRecorder()
		handler.ServeHTTP(file, newOperatorRequest(http.MethodGet, "/s/"+token+"/file?path=README.md", nil))
		if file.Code != http.StatusOK || !strings.Contains(file.Body.String(), "ContextPort handbook") || !strings.Contains(file.Body.String(), "sha256") {
			t.Fatalf("%s file page = %d %s", scope, file.Code, file.Body.String())
		}
		browse := httptest.NewRecorder()
		handler.ServeHTTP(browse, newOperatorRequest(http.MethodGet, "/s/"+token+"/browse", nil))
		if browse.Code != http.StatusNotFound {
			t.Fatalf("%s browse status = %d", scope, browse.Code)
		}
	}
}

func TestGuideRecordsAudit(t *testing.T) {
	dir := initGuideRepo(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(context.Background(), "contextport/handbook", dir, true, 1048576, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const raw = "capability-token-value"
	sum := sha256.Sum256([]byte(raw))
	now := time.Now()
	if _, err := st.CreateCapability(context.Background(), ws.ID, hex.EncodeToString(sum[:]), raw[:6], "read", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{Store: st})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, newOperatorRequest(http.MethodGet, "/s/"+raw+"/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	events, err := st.ListAudit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != "guide" || events[0].Path != "" {
		t.Fatalf("audit = %#v", events)
	}
}

func initGuideRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ContextPort handbook\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-b", "main")
	git("add", "README.md")
	git("-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}
