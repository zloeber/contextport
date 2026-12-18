package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanSummaryNamesHighRiskPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes", "token.txt"), []byte("ghp_exampleexampleexample\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "password.txt"), []byte("password = x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := scanVisible(dir, "", ".env,.env.*", true)
	if err != nil {
		t.Fatal(err)
	}
	views := highRiskViews(result.Findings)
	if len(views) != 1 || views[0].Path != "notes/token.txt" {
		t.Fatalf("views = %+v", views)
	}
	if strings.Contains(views[0].Rule, "ghp_") || strings.Contains(views[0].Path, "TOKEN") {
		t.Fatalf("summary included file contents: %+v", views[0])
	}

	open, err := scanVisible(dir, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	views = highRiskViews(open.Findings)
	if len(views) != 2 || views[0].Path != ".env" || views[1].Path != "notes/token.txt" {
		t.Fatalf("open views = %+v", views)
	}
	if strings.Contains(views[0].Rule, "TOKEN") {
		t.Fatalf("dotenv summary included file contents: %+v", views[0])
	}
}

func TestRiskFlashSummarizesPaths(t *testing.T) {
	views := make([]findingView, 9)
	for i := range views {
		views[i].Path = "f" + string(rune('0'+i))
	}
	msg := riskFlash("Scan found high-risk files", views, false)
	if !strings.Contains(msg, "f0") || !strings.Contains(msg, "and 1 more") {
		t.Fatalf("summary = %s", msg)
	}
	if strings.Contains(msg, "f8") {
		t.Fatalf("ninth path was listed: %s", msg)
	}
}
