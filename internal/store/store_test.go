package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/secretscan"
)

func TestSchemaMatchesMigration(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0001_init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != schema {
		t.Fatal("migrations/0001_init.sql drifted from internal/store/schema.sql")
	}
}

func TestRepositoryPublicationLifecycle(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	repo, err := st.CreateRepository(ctx, "contextport", "handbook", "main", "", ".env")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRepository(ctx, "contextport", "handbook", "main", "", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate error = %v", err)
	}

	findings := []secretscan.Finding{{
		Severity: secretscan.SeverityHigh,
		Type:     secretscan.FindingTypePath,
		Path:     ".env",
		Rule:     "dotenv file",
	}}
	scanned := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)
	if err := st.SaveScan(ctx, repo.ID, findings, scanned); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetRepository(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Findings) != 1 || loaded.Findings[0].Path != ".env" || loaded.ScannedAt == nil {
		t.Fatalf("scan was not stored: %#v", loaded)
	}

	expires := scanned.Add(time.Hour)
	pub, err := st.CreatePublication(ctx, repo.ID, "hash-1", "abcd12", expires, scanned)
	if err != nil {
		t.Fatal(err)
	}
	found, err := st.FindPublication(ctx, "hash-1")
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != pub.ID || found.Owner != "contextport" || found.Status(scanned) != "active" {
		t.Fatalf("publication = %#v", found)
	}
	if found.Status(expires.Add(time.Second)) != "expired" {
		t.Fatal("expected expiry")
	}
	if err := st.RevokePublication(ctx, pub.ID, scanned); err != nil {
		t.Fatal(err)
	}
	found, err = st.FindPublication(ctx, "hash-1")
	if err != nil {
		t.Fatal(err)
	}
	if found.Status(scanned) != "revoked" {
		t.Fatalf("status = %s", found.Status(scanned))
	}

	if err := st.AddAudit(ctx, pub.ID, "view", "README.md", "127.0.0.1:1", scanned); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].TokenPrefix != "abcd12" || events[0].Path != "README.md" {
		t.Fatalf("audit = %#v", events)
	}

	if err := st.DeleteRepository(ctx, repo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FindPublication(ctx, "hash-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted publication error = %v", err)
	}
}

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
