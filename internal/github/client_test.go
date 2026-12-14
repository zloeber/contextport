package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateTokenUnauthorized(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("authorization = %q", got)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))

	if err := client.ValidateToken(context.Background()); err == nil {
		t.Fatal("expected unauthorized error")
	}
}

func TestEmptyToken(t *testing.T) {
	client := NewClient("  ")
	if err := client.ValidateToken(context.Background()); err == nil {
		t.Fatal("expected missing token error")
	}
}

func TestGetRepoAndBlobRoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/handbook", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(RepoInfo{FullName: "acme/handbook", DefaultBranch: "main", Private: true})
	})
	mux.HandleFunc("/repos/acme/handbook/git/blobs/abc", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Blob{
			Content:  base64.StdEncoding.EncodeToString([]byte("hello")),
			Encoding: "base64",
			SHA:      "abc",
			Size:     5,
		})
	})
	client := testClient(t, mux)

	info, err := client.GetRepo(context.Background(), "acme", "handbook")
	if err != nil {
		t.Fatal(err)
	}
	if info.DefaultBranch != "main" {
		t.Fatalf("branch = %s", info.DefaultBranch)
	}
	body, err := client.GetBlob(context.Background(), "acme", "handbook", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "hello" {
		t.Fatalf("blob = %q", body)
	}
}

func TestGetTreeResolvesRef(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/handbook/commits/main", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"sha": "commitsha"})
	})
	mux.HandleFunc("/repos/acme/handbook/git/trees/commitsha", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "recursive=1" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(Tree{SHA: "commitsha", Tree: []TreeEntry{{Path: "README.md", Type: "blob", SHA: "f1"}}})
	})
	client := testClient(t, mux)

	tree, err := client.GetTree(context.Background(), "acme", "handbook", "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Tree) != 1 || tree.Tree[0].Path != "README.md" {
		t.Fatalf("tree = %#v", tree.Tree)
	}
}

func TestGetTreeMissingRef(t *testing.T) {
	client := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	if _, err := client.GetTree(context.Background(), "acme", "handbook", "missing"); err == nil {
		t.Fatal("expected missing ref error")
	}
}

func TestParseOwnerRepo(t *testing.T) {
	owner, repo, err := ParseOwnerRepo(" acme/handbook ")
	if err != nil {
		t.Fatal(err)
	}
	if owner != "acme" || repo != "handbook" {
		t.Fatalf("got %s/%s", owner, repo)
	}
	if _, _, err := ParseOwnerRepo("handbook"); err == nil {
		t.Fatal("expected error")
	}
	if _, _, err := ParseOwnerRepo("acme/handbook/extra"); err == nil {
		t.Fatal("expected error")
	}
}

func testClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client := NewClient("test-token")
	client.baseURL = srv.URL
	client.httpClient = srv.Client()
	return client
}
