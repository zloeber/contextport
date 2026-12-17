package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/filter"
)

func TestDashboardAndGuestPublication(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	body := get(t, client, srv.URL+"/")
	if !strings.Contains(body, "ContextPort") || !strings.Contains(body, "contextport/handbook") {
		t.Fatalf("dashboard missing expected copy: %s", body)
	}
	postForm(t, client, srv.URL+"/repos", url.Values{
		"csrf":       {csrfFrom(t, body)},
		"repository": {"contextport/handbook"},
		"branch":     {"main"},
		"allow":      {""},
		"deny":       {filter.DefaultDeny},
	})
	dash := get(t, client, srv.URL+"/")
	if !strings.Contains(dash, "contextport/handbook") {
		t.Fatalf("repository was not listed: %s", dash)
	}
	revealed := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, dash)},
		"repository_id": {repositoryID(t, dash)},
		"ttl":           {"1h"},
	})
	link := guestLink(t, revealed)
	page := get(t, client, link)
	if !strings.Contains(page, "contextport/handbook") || !strings.Contains(page, "Do not ask for a GitHub token.") {
		t.Fatalf("guide = %s", page)
	}
	if !strings.Contains(page, "/api/tree") || !strings.Contains(page, "/api/blob") {
		t.Fatalf("guide missing endpoints: %s", page)
	}
	if strings.Contains(page, "/api/commits") {
		t.Fatalf("guide still advertises commits: %s", page)
	}
	if !strings.Contains(page, "File browser") || !strings.Contains(page, "/browse") {
		t.Fatalf("guide missing browser link: %s", page)
	}
	if strings.Contains(page, "guest.js") || strings.Contains(page, "ContextPort handbook") {
		t.Fatalf("guide leaked the browser or file body: %s", page)
	}
	browse := get(t, client, strings.TrimRight(link, "/")+"/browse")
	if !strings.Contains(browse, "guest.js") || !strings.Contains(browse, "contextport/handbook") {
		t.Fatalf("browse = %s", browse)
	}
	browseSlash := get(t, client, strings.TrimRight(link, "/")+"/browse/")
	if !strings.Contains(browseSlash, "guest.js") {
		t.Fatalf("browse slash = %s", browseSlash)
	}
	tree := get(t, client, strings.TrimRight(link, "/")+"/api/tree")
	if strings.Contains(tree, ".env") || strings.Contains(tree, "secrets/note.txt") {
		t.Fatalf("tree leaked hidden files: %s", tree)
	}
	if !strings.Contains(tree, "README.md") {
		t.Fatalf("tree = %s", tree)
	}
	blob := get(t, client, strings.TrimRight(link, "/")+"/api/blob?path=README.md")
	if !strings.Contains(blob, "ContextPort handbook") {
		t.Fatalf("blob = %s", blob)
	}
	hidden := clientDo(t, client, http.MethodGet, strings.TrimRight(link, "/")+"/api/blob?path=.env", nil)
	if hidden.StatusCode != http.StatusNotFound {
		t.Fatalf("hidden blob status = %d", hidden.StatusCode)
	}
	_ = hidden.Body.Close()
	postOnly := clientDo(t, client, http.MethodPost, link, nil)
	if postOnly.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("post guest status = %d", postOnly.StatusCode)
	}
	_ = postOnly.Body.Close()

	again := get(t, client, srv.URL+"/")
	if strings.Contains(again, link) {
		t.Fatal("capability link was shown twice")
	}
}

func TestOperatorLogin(t *testing.T) {
	cfg := config.Default()
	cfg.OperatorToken = "desk-token"
	handler := newTestHandler(t, cfg)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := srv.Client()
	client.Jar = jar

	login := get(t, client, srv.URL+"/login")
	if !strings.Contains(login, "Operator token") {
		t.Fatalf("login page = %s", login)
	}
	failed := postForm(t, client, srv.URL+"/login", url.Values{
		"csrf":     {csrfFrom(t, login)},
		"password": {"nope"},
	})
	if !strings.Contains(failed, "Sign in failed") {
		t.Fatalf("expected failure, got %s", failed)
	}
	home := postForm(t, client, srv.URL+"/login", url.Values{
		"csrf":     {csrfFrom(t, failed)},
		"password": {"desk-token"},
	})
	if !strings.Contains(home, "Add a repository") {
		t.Fatalf("dashboard after login = %s", home)
	}
}

func TestBlockedPublication(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	srv := httptest.NewServer(handler)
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
		"deny":       {""},
	})
	dash := get(t, client, srv.URL+"/")
	blocked := postForm(t, client, srv.URL+"/publications", url.Values{
		"csrf":          {csrfFrom(t, dash)},
		"repository_id": {repositoryID(t, dash)},
		"ttl":           {"24h"},
	})
	if !strings.Contains(blocked, "Publication blocked") {
		t.Fatalf("expected block, got %s", blocked)
	}
}

func get(t *testing.T, client *http.Client, rawURL string) string {
	t.Helper()
	res := clientDo(t, client, http.MethodGet, rawURL, nil)
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d", rawURL, res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func postForm(t *testing.T, client *http.Client, rawURL string, values url.Values) string {
	t.Helper()
	res, err := client.PostForm(rawURL, values)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST %s status = %d body = %s", rawURL, res.StatusCode, body)
	}
	return string(body)
}

func clientDo(t *testing.T, client *http.Client, method, rawURL string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func repositoryID(t *testing.T, body string) string {
	t.Helper()
	const key = `name="repository_id"`
	i := strings.Index(body, key)
	if i < 0 {
		t.Fatalf("repository select not found")
	}
	const opt = `value="`
	j := strings.Index(body[i:], opt)
	if j < 0 {
		t.Fatal("option value not found")
	}
	rest := body[i+j+len(opt):]
	end := strings.IndexByte(rest, '"')
	return rest[:end]
}

func guestLink(t *testing.T, body string) string {
	t.Helper()
	const marker = "/s/"
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatalf("guest link missing: %s", body)
	}
	start := strings.LastIndex(body[:i], "http")
	if start < 0 {
		t.Fatal("guest link scheme missing")
	}
	end := i
	for end < len(body) {
		switch body[end] {
		case '<', '"', ' ', '\n':
			return body[start:end]
		}
		end++
	}
	t.Fatal("guest link end missing")
	return ""
}
