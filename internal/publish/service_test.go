package publish

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/store"
)

func TestPublishBlocksVisibleSecrets(t *testing.T) {
	svc := newTestService(t)
	repo, err := svc.AddRepository(context.Background(), "contextport/handbook", "main", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = svc.Publish(context.Background(), repo.ID, time.Hour)
	var blocked *SecretBlockError
	if !errors.As(err, &blocked) {
		t.Fatalf("expected secret block, got %v", err)
	}
}

func TestPublishAndReadFilteredTree(t *testing.T) {
	svc := newTestService(t)
	repo, err := svc.AddRepository(context.Background(), "contextport/handbook", "", "", DefaultDeny)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Branch != "main" {
		t.Fatalf("branch = %s", repo.Branch)
	}
	raw, _, err := svc.Publish(context.Background(), repo.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, resolved, err := svc.Resolve(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := svc.VisibleTree(context.Background(), resolved)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range tree.Tree {
		if entry.Path == ".env" || entry.Path == "secrets/note.txt" {
			t.Fatalf("hidden path visible: %s", entry.Path)
		}
	}
	file, err := svc.ReadFile(context.Background(), resolved, "README.md")
	if err != nil {
		t.Fatal(err)
	}
	if file.Content == "" || file.Binary {
		t.Fatalf("readme = %#v", file)
	}
	if _, err := svc.ReadFile(context.Background(), resolved, ".env"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden file error = %v", err)
	}
	if _, err := svc.ReadFile(context.Background(), resolved, "../README.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("traversal error = %v", err)
	}
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, github.NewDemo(), secretscan.New(secretscan.Options{ScanContent: true}), true)
}
