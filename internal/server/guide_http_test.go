package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/store"
)

type failTree struct{}

func (failTree) ValidateToken(context.Context) error { return nil }
func (failTree) GetRepo(context.Context, string, string) (*github.RepoInfo, error) {
	return &github.RepoInfo{}, nil
}
func (failTree) GetTree(context.Context, string, string, string) (*github.Tree, error) {
	return nil, context.DeadlineExceeded
}
func (failTree) GetBlob(context.Context, string, string, string) ([]byte, error) {
	return nil, context.DeadlineExceeded
}
func (failTree) GetCommits(context.Context, string, string, string) ([]github.CommitInfo, error) {
	return nil, context.DeadlineExceeded
}

func TestGuideTreeFailureAndMissingCapability(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	repo, err := st.CreateRepository(context.Background(), "acme", "widgets", "main", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const raw = "capability-token-value"
	if _, err := st.CreatePublication(context.Background(), repo.ID, publish.HashToken(raw), raw[:6], time.Now().Add(time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	hub := publish.New(st, failTree{}, secretscan.New(secretscan.Options{}), false)
	handler := NewHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{Store: st, Hub: hub})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/s/"+raw+"/", nil)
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
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/s/missing-token/browse", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("browse status = %d", missing.Code)
	}
	if strings.Contains(missing.Body.String(), "Do not ask for a GitHub token.") {
		t.Fatal("missing capability rendered the guide")
	}
}

func TestGuideRecordsAudit(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	repo, err := st.CreateRepository(context.Background(), "contextport", "handbook", "main", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const raw = "capability-token-value"
	if _, err := st.CreatePublication(context.Background(), repo.ID, publish.HashToken(raw), raw[:6], time.Now().Add(time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	hub := publish.New(st, github.NewDemo(), secretscan.New(secretscan.Options{ScanContent: true}), true)
	handler := NewHandler(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", Dependencies{Store: st, Hub: hub})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/"+raw+"/", nil))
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
