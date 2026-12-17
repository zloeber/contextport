# Guest Reading Guide Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Make the copied guest URL a no-script reading guide, and move the file browser to `/browse`.

**Architecture:** Pure helpers turn a filtered GitHub tree into orientation links and a top-level map. `GET /s/{token}/` renders that model. `GET /s/{token}/browse` keeps today's file browser. Both listeners already share `registerGuest`.

**Tech Stack:** Go 1.26, `net/http`, `html/template`, existing `publish.Service` and demo handbook. No new module dependency.

## Global Constraints

- `GET /s/{token}` still redirects to `GET /s/{token}/`.
- `GET /s/{token}/` renders the guide. The response contains no `guest.js` and no other script.
- `GET /s/{token}/browse` and `GET /s/{token}/browse/` render the current file browser, including `guest.js` and `data-api="/s/{token}/api"`.
- `GET /s/{token}/api/tree`, `/api/blob`, and `/api/commits` stay as they are.
- The guide and the browser use the same capability check, path filter, rate limit, and audit path as the guest API. An unknown, expired, or revoked capability is 404 and does not render the guide.
- The guide body does not include file contents.
- The dashboard keeps copying the root guest URL. No new environment variable.
- Both listeners register guest routes through `registerGuest`. The guest listener still does not serve the dashboard, login, health, or operator routes.
- Logs stay JSON `log/slog` and do not include the capability.
- A successful guide records one audit event with action `guide` and an empty path. A 404 or 502 records nothing new. Opening `/browse` does not add an audit event.
- `{origin}` uses `https` when `r.TLS` is set, or the first comma-separated `X-Forwarded-Proto` value trims to `https` (case-insensitive), or `Cf-Visitor` is valid JSON whose `scheme` is `https` (case-insensitive). Otherwise `http`. An invalid `Cf-Visitor` is ignored.
- Orientation order is `README.md`, `AGENTS.md`, `CLAUDE.md`, `.pattern/ROUTER.md`, then sorted paths that are `docs/architecture.md`, `docs/architecture/overview.md`, `.pattern/context/architecture.md`, or `docs/` plus a final segment of `architecture.md` or `overview.md`. No path is listed twice.
- Map rows are `{name} · {n} entries`. Directories first, then files, each group sorted by name. A name is a file only when its only entry is a blob whose path equals that name. More than 40 names shows the first 40 and `The tree endpoint lists the rest.`
- Empty copy is exactly `None of the usual orientation files are in this tree.` and `This tree is empty.`
- Tree-read failure is HTTP 502 HTML containing `repository could not be read` and the three endpoint URLs, with no map and no orientation list.
- `task check` does not contact Cloudflare or GitHub.

---

### Task 1: Guide model

**Files:**
- Create: `internal/server/guide.go`
- Test: `internal/server/guide_test.go`

**Interfaces:**
- Consumes: `github.TreeEntry` (`Path`, `Type`)
- Produces: `requestOrigin(r *http.Request) string`, `orientationPaths(entries []github.TreeEntry) []string`, `guideRow` (`Name string`, `Count int`, `Dir bool`), `guideMap(entries []github.TreeEntry) (rows []guideRow, rest bool)`

- [x] **Step 1: Write the failing test**

Create `internal/server/guide_test.go`:

```go
package server

import (
	"net/http"
	"testing"

	"github.com/zloeber/contextport/internal/github"
)

func TestRequestOrigin(t *testing.T) {
	plain := httptestRequest("http://127.0.0.1:8080/s/tok/")
	if got := requestOrigin(plain); got != "http://127.0.0.1:8080" {
		t.Fatalf("origin = %s", got)
	}
	forwarded := httptestRequest("http://contextport.example.com/s/tok/")
	forwarded.Header.Set("X-Forwarded-Proto", "HTTPS, http")
	if got := requestOrigin(forwarded); got != "https://contextport.example.com" {
		t.Fatalf("forwarded origin = %s", got)
	}
	cf := httptestRequest("http://contextport.example.com/s/tok/")
	cf.Header.Set("Cf-Visitor", `{"scheme":"https"}`)
	if got := requestOrigin(cf); got != "https://contextport.example.com" {
		t.Fatalf("cf origin = %s", got)
	}
	bad := httptestRequest("http://127.0.0.1:8080/s/tok/")
	bad.Header.Set("Cf-Visitor", "not-json")
	if got := requestOrigin(bad); got != "http://127.0.0.1:8080" {
		t.Fatalf("bad cf origin = %s", got)
	}
}

func httptestRequest(raw string) *http.Request {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		panic(err)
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
	var internal guideRow
	var readme guideRow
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
	many := make([]github.TreeEntry, 41)
	for i := range many {
		many[i] = github.TreeEntry{Path: string(rune('A'+i%26)) + string(rune('a'+i)), Type: "blob"}
	}
	// 41 distinct top-level blob names built below, not from the rune loop above.
	many = make([]github.TreeEntry, 0, 41)
	for i := 0; i < 41; i++ {
		many = append(many, github.TreeEntry{Path: "f" + fmtInt(i), Type: "blob"})
	}
	rows, rest = guideMap(many)
	if !rest || len(rows) != 40 {
		t.Fatalf("capped map len=%d rest=%v", len(rows), rest)
	}
	if rows[0].Name != "f0" {
		t.Fatalf("first capped row = %#v", rows[0])
	}
}

func fmtInt(n int) string {
	return fmtSprintf(n)
}
```

Replace the clumsy helpers before running: use `fmt.Sprintf` and `net/http` `http.NewRequest` directly in the test. The file that is committed is the cleaned version in Step 3's sibling test file below. Step 1 creates this cleaned file instead of the draft above:

```go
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
```

String order of `f0` … `f40` puts `f0` first and `f40` last, so the first 40 rows include `f0` and omit `f40`.

- [x] **Step 2: Run test to verify it fails**

Run: `go test -count=1 ./internal/server/ -run 'TestRequestOrigin|TestOrientationAndMap'`

Expected: FAIL because `requestOrigin` is undefined.

- [x] **Step 3: Write minimal implementation**

Create `internal/server/guide.go`:

```go
package server

import (
	"encoding/json"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/zloeber/contextport/internal/github"
)

type guideRow struct {
	Name  string
	Count int
	Dir   bool
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || forwardedHTTPS(r.Header.Get("X-Forwarded-Proto")) || cfVisitorHTTPS(r.Header.Get("Cf-Visitor")) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func forwardedHTTPS(value string) bool {
	if value == "" {
		return false
	}
	first := strings.TrimSpace(strings.Split(value, ",")[0])
	return strings.EqualFold(first, "https")
}

func cfVisitorHTTPS(value string) bool {
	if value == "" {
		return false
	}
	var body struct {
		Scheme string `json:"scheme"`
	}
	if err := json.Unmarshal([]byte(value), &body); err != nil {
		return false
	}
	return strings.EqualFold(body.Scheme, "https")
}

func orientationPaths(entries []github.TreeEntry) []string {
	blobs := map[string]struct{}{}
	for _, entry := range entries {
		if entry.Type == "blob" {
			blobs[entry.Path] = struct{}{}
		}
	}
	primary := []string{"README.md", "AGENTS.md", "CLAUDE.md", ".pattern/ROUTER.md"}
	out := make([]string, 0, 4)
	seen := map[string]struct{}{}
	for _, item := range primary {
		if _, ok := blobs[item]; ok {
			out = append(out, item)
			seen[item] = struct{}{}
		}
	}
	extra := make([]string, 0)
	for item := range blobs {
		if _, ok := seen[item]; ok {
			continue
		}
		if architectureDoc(item) {
			extra = append(extra, item)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

func architectureDoc(item string) bool {
	switch item {
	case "docs/architecture.md", "docs/architecture/overview.md", ".pattern/context/architecture.md":
		return true
	}
	if !strings.HasPrefix(item, "docs/") {
		return false
	}
	base := path.Base(item)
	return base == "architecture.md" || base == "overview.md"
}

func guideMap(entries []github.TreeEntry) ([]guideRow, bool) {
	type acc struct {
		count int
		file  bool
	}
	by := map[string]*acc{}
	for _, entry := range entries {
		name := entry.Path
		if i := strings.IndexByte(entry.Path, '/'); i >= 0 {
			name = entry.Path[:i]
		}
		item := by[name]
		if item == nil {
			item = &acc{file: true}
			by[name] = item
		}
		item.count++
		if entry.Path != name || entry.Type != "blob" {
			item.file = false
		}
	}
	dirs := make([]guideRow, 0)
	files := make([]guideRow, 0)
	for name, item := range by {
		row := guideRow{Name: name, Count: item.count, Dir: !item.file}
		if item.file {
			files = append(files, row)
		} else {
			dirs = append(dirs, row)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	rows := append(dirs, files...)
	if len(rows) > 40 {
		return rows[:40], true
	}
	return rows, false
}
```

The cap assertion stays `len(rows) == 40`, `rest == true`, and `rows[0].Name == "f0"`. `f40` is the name left off the page.

- [x] **Step 4: Run test to verify it passes**

Run: `go test -count=1 ./internal/server/ -run 'TestRequestOrigin|TestOrientationAndMap'`

Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/server/guide.go internal/server/guide_test.go
git commit -m "$(cat <<'EOF'
feat: build a guest guide map from the filtered tree

EOF
)"
```

---

### Task 2: Serve the guide and keep the browser

**Files:**
- Create: `web/templates/guide.tmpl`
- Modify: `internal/server/server.go` (`registerGuest`)
- Modify: `internal/server/guest.go` (`guestPage` stays the browser; add `guestGuide`)
- Modify: `internal/server/operator.go` (`renderStatus`)
- Modify: `web/static/app.css`
- Modify: `internal/server/flow_test.go`
- Modify: `internal/server/tunnel_test.go`
- Test: `internal/server/guide_http_test.go`

**Interfaces:**
- Consumes: `requestOrigin`, `orientationPaths`, `guideMap`, `guideRow`, `resolveGuest`, `render`, `publish.VisibleTree`, `publish.Record`
- Produces: `GET /s/{token}/` guide HTML, `GET /s/{token}/browse` file browser

- [x] **Step 1: Write the failing HTTP tests**

In `internal/server/flow_test.go`, replace the root-page assertions:

```go
	page := get(t, client, link)
	if !strings.Contains(page, "contextport/handbook") || !strings.Contains(page, "Do not ask for a GitHub token.") {
		t.Fatalf("guide = %s", page)
	}
	if !strings.Contains(page, "/api/tree") || !strings.Contains(page, "/api/blob") || !strings.Contains(page, "/api/commits") {
		t.Fatalf("guide missing endpoints: %s", page)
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
```

Leave the tree, blob, hidden file, and POST assertions as they are.

Add `POST /s/token/browse` to `TestGuestListenerIsGuestOnly` in `internal/server/tunnel_test.go`, expecting 405, next to the existing `POST /s/token/` check.

Create `internal/server/guide_http_test.go` with a failing source and a direct publication:

```go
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
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test -count=1 ./internal/server/ -run 'TestDashboardAndGuestPublication|TestGuideTreeFailureAndMissingCapability|TestGuestListenerIsGuestOnly'`

Expected: FAIL. The dashboard test fails because the root page still contains `guest.js`. The failure test fails because the status is 200. The listener test fails because `POST /s/token/browse` is 404 until the route exists.

- [x] **Step 3: Write the template, route, and handler**

Add `renderStatus` next to `render` in `internal/server/operator.go`:

```go
func (h *handler) renderStatus(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := h.tmpl.ExecuteTemplate(w, name, data); err != nil {
		h.logger.Error("template render failed", "error", err, "template", name)
	}
}
```

`render` stays for 200 pages. `renderStatus` is required because `render` would set headers after `WriteHeader`.

Replace `registerGuest` in `internal/server/server.go`:

```go
func registerGuest(mux *http.ServeMux, h *handler) {
	mux.HandleFunc("GET /s/{token}", h.guestRedirect)
	mux.HandleFunc("GET /s/{token}/{$}", h.guestGuide)
	mux.HandleFunc("GET /s/{token}/browse", h.guestPage)
	mux.HandleFunc("GET /s/{token}/browse/", h.guestPage)
	mux.HandleFunc("GET /s/{token}/api/tree", h.guestTree)
	mux.HandleFunc("GET /s/{token}/api/blob", h.guestBlob)
	mux.HandleFunc("GET /s/{token}/api/commits", h.guestCommits)
}
```

Add this type and handler to `internal/server/guest.go`. Keep `guestPage` as the file browser.

```go
type guidePage struct {
	Repo       string
	Branch     string
	Expires    string
	Intro      string
	TreeURL    string
	BlobURL    string
	CommitsURL string
	BrowseURL  string
	Start      []string
	StartHrefs []string
	Map        []guideRow
	MapRest    bool
	MapEmpty   bool
	TreeError  bool
}

func (h *handler) guestGuide(w http.ResponseWriter, r *http.Request) {
	pub, repo, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	token := r.PathValue("token")
	origin := requestOrigin(r)
	base := origin + "/s/" + token
	page := guidePage{
		Repo:       repo.Owner + "/" + repo.Name,
		Branch:     repo.Branch,
		Expires:    pub.ExpiresAt.Format("02 Jan 2006 15:04 UTC"),
		Intro:      "This is a filtered, read-only view of " + repo.Owner + "/" + repo.Name + " on " + repo.Branch + " until " + pub.ExpiresAt.Format("02 Jan 2006 15:04 UTC") + ". The secret is this URL. A 404 means the link is expired, revoked, or the path was filtered. Do not ask for a GitHub token.",
		TreeURL:    base + "/api/tree",
		BlobURL:    base + "/api/blob",
		CommitsURL: base + "/api/commits",
		BrowseURL:  base + "/browse",
	}
	tree, err := h.hub.VisibleTree(r.Context(), repo)
	if err != nil {
		page.TreeError = true
		h.renderStatus(w, http.StatusBadGateway, "guide", page)
		return
	}
	paths := orientationPaths(tree.Tree)
	page.Start = paths
	page.StartHrefs = make([]string, len(paths))
	for i, item := range paths {
		page.StartHrefs[i] = page.BlobURL + "?path=" + url.QueryEscape(item)
	}
	page.Map, page.MapRest = guideMap(tree.Tree)
	page.MapEmpty = len(tree.Tree) == 0
	h.hub.Record(r.Context(), pub.ID, "guide", "", r.RemoteAddr)
	h.render(w, "guide", page)
}
```

Import `net/url` in `guest.go`.

Create `web/templates/guide.tmpl`:

```html
{{define "guide"}}
<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <meta name="robots" content="noindex" />
    <title>{{.Repo}} · ContextPort</title>
    <link rel="icon" href="/static/favicon.svg" />
    <link rel="stylesheet" href="/static/app.css" />
  </head>
  <body class="guest">
    <header class="guest-bar">
      <p class="wordmark">ContextPort</p>
      <div>
        <h1>{{.Repo}}</h1>
        <p>{{.Branch}} · read only · until {{.Expires}}</p>
      </div>
    </header>
    <article class="guide">
      <section>
        <h2>What this is</h2>
        <p>{{.Intro}}</p>
      </section>
      <section>
        <h2>How to read</h2>
        <p>List the tree first. Open only the files the task needs.</p>
        <ul>
          <li><code>GET {{.TreeURL}}</code> returns <code>{"entries":[{"path","type","size"}]}</code>. <code>type</code> is <code>blob</code> or <code>tree</code>.</li>
          <li><code>GET {{.BlobURL}}?path=</code> returns one file. Skip a response with <code>binary</code> or <code>too_large</code> set. <code>content</code> is omitted for those.</li>
          <li><code>GET {{.CommitsURL}}</code> returns <code>{"commits":[{"sha","message","author","date"}]}</code>. Use it only when the question is about history.</li>
        </ul>
      </section>
      {{if not .TreeError}}
      <section>
        <h2>Where to start</h2>
        {{if .Start}}
        <ul>
          {{range $i, $path := .Start}}
          <li><a href="{{index $.StartHrefs $i}}">{{$path}}</a></li>
          {{end}}
        </ul>
        {{else}}
        <p>None of the usual orientation files are in this tree.</p>
        {{end}}
      </section>
      <section>
        <h2>Then pick a task</h2>
        <p>Understand the system. Read the orientation files, then the process entrypoint and the module file.</p>
        <p>Review or change one area. Open that directory, the tests beside it, and the file that wires it in.</p>
        <p>Trace a bug. Open the file named by the error, its test, then commits.</p>
      </section>
      <section>
        <h2>Map</h2>
        {{if .MapEmpty}}
        <p>This tree is empty.</p>
        {{else}}
        <ul>
          {{range .Map}}
          <li>{{.Name}} · {{.Count}} entries</li>
          {{end}}
        </ul>
        {{if .MapRest}}<p>The tree endpoint lists the rest.</p>{{end}}
        {{end}}
      </section>
      {{else}}
      <p>repository could not be read</p>
      {{end}}
      <p><a href="{{.BrowseURL}}">File browser</a></p>
    </article>
  </body>
</html>
{{end}}
```

Append to `web/static/app.css`:

```css
.guide { max-width: 42rem; padding: 1.25rem 1.2rem 3rem; display: grid; gap: 1.1rem; }
.guide h2 { font-size: 0.95rem; margin: 0; }
.guide p, .guide li { line-height: 1.45; }
.guide a { color: inherit; }
.guide code { font-family: var(--mono); font-size: 0.84rem; }
```

The 502 page still includes the three endpoint URLs because those sections render before the `TreeError` branch. It does not render Where to start or Map. `README.md` must not appear: the failure test's repo has no tree, and the intro does not name `README.md`. The handbook success test still expects `README.md` only on the blob, not as a ban on the guide. The guide for the handbook will contain the path `README.md` as an orientation link. That is required. The banned phrase is `ContextPort handbook`, which is file content.

- [x] **Step 4: Run tests to verify they pass**

Run: `go test -count=1 ./internal/server/ -run 'TestDashboardAndGuestPublication|TestGuideTreeFailureAndMissingCapability|TestGuestListenerIsGuestOnly|TestRequestOrigin|TestOrientationAndMap'`

Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/server/guest.go internal/server/server.go internal/server/operator.go internal/server/flow_test.go internal/server/tunnel_test.go internal/server/guide_http_test.go web/templates/guide.tmpl web/static/app.css
git commit -m "$(cat <<'EOF'
feat: serve a reading guide at the guest URL

EOF
)"
```

---

### Task 3: Document the guide and the browser path

**Files:**
- Modify: `README.md`
- Modify: `site/index.md`
- Modify: `.pattern/context/architecture.md`
- Modify: `.agents/skills/use-contextport/SKILL.md`
- Modify: `.agents/skills/operate-contextport/SKILL.md`
- Modify: `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`
- Modify: `docs/superpowers/specs/2026-12-16-guest-guide-design.md` (status line to `Implemented`)
- Modify: `.pattern/ROUTER.md` only if the guest-guide row is missing

**Interfaces:**
- Consumes: the routes from Task 2
- Produces: docs that call `/s/{capability}/` the reading guide and `/browse` the file browser

- [x] **Step 1: Update the sentences**

In `README.md` and `site/index.md`, replace:

`The HTML page at /s/{capability}/ is the human browser.`

with:

`The HTML page at /s/{capability}/ is a reading guide. /s/{capability}/browse is the file browser.`

In `README.md` Current status, replace `Guests open `/s/{capability}/` and browse the filtered tree.` with `Guests open `/s/{capability}/` for a reading guide and `/s/{capability}/browse` for the file browser.`

Apply that same Current status sentence in `site/index.md` if it has the old sentence.

In `.pattern/context/architecture.md`, change the guest row to:

`| `GET /s/{token}/` | Guest reading guide |`

and add:

`| `GET /s/{token}/browse` | Guest file browser |`

In `.agents/skills/use-contextport/SKILL.md`, after the normalize step, add:

`The HTML at {base}/ is a reading guide with these same three calls and a map of the tree. {base}/browse is the file browser for a person. Read the repository with the three API calls.`

In `.agents/skills/operate-contextport/SKILL.md`, replace the last paragraph with:

`Give the guest URL to the chat that should read the files. That URL opens a reading guide. The file browser is at the same URL plus /browse. That chat uses the use-contextport skill. It calls GET /s/{capability}/api/tree and GET /s/{capability}/api/blob?path=.`

In `docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md`, add `GET /s/{token}/browse` to the guest listener route list.

Set the status line of `docs/superpowers/specs/2026-12-16-guest-guide-design.md` to `Implemented`.

Confirm `.pattern/ROUTER.md` already contains `docs/superpowers/specs/2026-12-16-guest-guide-design.md`.

- [x] **Step 2: Check the docs and the server tests**

Run: `go test -count=1 ./internal/server/`

Expected: PASS

Run: `task check`

Expected: PASS. This is the quality gate. It does not contact Cloudflare or GitHub.

- [x] **Step 3: Commit**

```bash
git add README.md site/index.md .pattern/context/architecture.md .agents/skills/use-contextport/SKILL.md .agents/skills/operate-contextport/SKILL.md docs/superpowers/specs/2026-12-14-cloudflare-tunnel-design.md docs/superpowers/specs/2026-12-16-guest-guide-design.md .pattern/ROUTER.md docs/superpowers/plans/2026-12-16-guest-guide.md
git commit -m "$(cat <<'EOF'
docs: point guests at the reading guide and the file browser

EOF
)"
```

The plan file itself is included in this commit if it was not committed earlier.
