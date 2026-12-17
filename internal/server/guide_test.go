package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/zloeber/contextport/internal/github"
)

func TestRequestOrigin(t *testing.T) {
	plain := newRequest(t, "http://127.0.0.1:8080/s/tok/")
	if got := requestOrigin(plain); got != "http://127.0.0.1:8080" {
		t.Fatalf("origin = %s", got)
	}
	forwarded := newRequest(t, "http://contextport.example.com/s/tok/")
	forwarded.Header.Set("X-Forwarded-Proto", "HTTPS, http")
	if got := requestOrigin(forwarded); got != "https://contextport.example.com" {
		t.Fatalf("forwarded origin = %s", got)
	}
	cf := newRequest(t, "http://contextport.example.com/s/tok/")
	cf.Header.Set("Cf-Visitor", `{"scheme":"https"}`)
	if got := requestOrigin(cf); got != "https://contextport.example.com" {
		t.Fatalf("cf origin = %s", got)
	}
	bad := newRequest(t, "http://127.0.0.1:8080/s/tok/")
	bad.Header.Set("Cf-Visitor", "not-json")
	if got := requestOrigin(bad); got != "http://127.0.0.1:8080" {
		t.Fatalf("bad cf origin = %s", got)
	}
}

func newRequest(t *testing.T, raw string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestOrientationAndMap(t *testing.T) {
	entries := []github.TreeEntry{
		{Path: "README.md", Type: "blob"},
		{Path: "docs/architecture/overview.md", Type: "blob"},
		{Path: "docs/other/overview.md", Type: "blob"},
		{Path: "docs/readme.txt", Type: "blob"},
		{Path: "internal", Type: "tree"},
		{Path: "internal/server", Type: "tree"},
		{Path: "internal/server/guide.go", Type: "blob"},
		{Path: "AGENTS.md", Type: "blob"},
	}
	got := orientationPaths(entries)
	want := []string{"README.md", "AGENTS.md", "docs/architecture/overview.md", "docs/other/overview.md"}
	if len(got) != len(want) {
		t.Fatalf("orientation = %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("orientation = %#v", got)
		}
	}
	rows, rest := guideMap(entries)
	if rest {
		t.Fatal("did not expect a remainder")
	}
	if len(rows) < 2 || rows[0].Name != "docs" || rows[0].Count != 3 || !rows[0].Dir {
		t.Fatalf("map = %#v", rows)
	}
	var internal, readme guideRow
	for _, row := range rows {
		switch row.Name {
		case "internal":
			internal = row
		case "README.md":
			readme = row
		}
	}
	if !internal.Dir || internal.Count != 3 {
		t.Fatalf("internal = %#v", internal)
	}
	if readme.Dir || readme.Count != 1 {
		t.Fatalf("readme = %#v", readme)
	}
	many := make([]github.TreeEntry, 0, 41)
	for i := 0; i < 41; i++ {
		many = append(many, github.TreeEntry{Path: fmt.Sprintf("f%d", i), Type: "blob"})
	}
	rows, rest = guideMap(many)
	if !rest || len(rows) != 40 {
		t.Fatalf("capped map len=%d rest=%v", len(rows), rest)
	}
	if rows[0].Name != "f0" {
		t.Fatalf("first capped row = %#v", rows[0])
	}
}
