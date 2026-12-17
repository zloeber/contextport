package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestWorkspaceReadTreeAndBlob(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")

	treeRec := fx.get(fx.operator, "/api/v1/tree", fx.token)
	if treeRec.Code != http.StatusOK {
		t.Fatalf("tree status = %d body = %s", treeRec.Code, redactWorkspace(treeRec.Body.String(), fx))
	}
	var tree struct {
		Entries []struct {
			Path   string `json:"path"`
			Type   string `json:"type"`
			Size   int64  `json:"size"`
			SHA256 string `json:"sha256"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(treeRec.Body.Bytes(), &tree); err != nil {
		t.Fatalf("tree json: %v", err)
	}
	readmeHash := hashBytes(t, []byte("hello\n"))
	var sawReadme, sawNotes bool
	for _, entry := range tree.Entries {
		if strings.Contains(entry.Path, fx.root) || filepath.IsAbs(entry.Path) {
			t.Fatalf("tree path %q is not workspace-relative", entry.Path)
		}
		switch entry.Path {
		case "README.md":
			sawReadme = true
			if entry.Type != "file" || entry.Size != int64(len("hello\n")) || entry.SHA256 != readmeHash {
				t.Fatalf("README.md = %+v", entry)
			}
		case "notes":
			sawNotes = true
			if entry.Type != "dir" || entry.SHA256 != "" {
				t.Fatalf("notes = %+v", entry)
			}
		case ".env", "ignored.txt":
			t.Fatalf("tree listed %s", entry.Path)
		}
	}
	if !sawReadme || !sawNotes {
		t.Fatalf("entries = %+v", tree.Entries)
	}

	blobRec := fx.get(fx.operator, "/api/v1/blob?path=README.md", fx.token)
	if blobRec.Code != http.StatusOK {
		t.Fatalf("blob status = %d body = %s", blobRec.Code, redactWorkspace(blobRec.Body.String(), fx))
	}
	var blob struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		SHA256  string `json:"sha256"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(blobRec.Body.Bytes(), &blob); err != nil {
		t.Fatalf("blob json: %v", err)
	}
	if blob.Path != "README.md" || blob.Size != int64(len("hello\n")) || blob.SHA256 != readmeHash || blob.Content != "hello\n" {
		t.Fatalf("blob = %+v", blob)
	}

	denied := fx.get(fx.operator, "/api/v1/blob?path=.env", fx.token)
	if denied.Code != http.StatusNotFound {
		t.Fatalf("blob .env status = %d", denied.Code)
	}
	deniedBody := denied.Body.String()
	if strings.Contains(deniedBody, fx.root) || strings.Contains(deniedBody, "SECRET") || strings.Contains(deniedBody, fx.token) {
		t.Fatalf("blob .env response leaks the workspace, the file, or the token")
	}
	var deniedPayload map[string]string
	if err := json.Unmarshal(denied.Body.Bytes(), &deniedPayload); err != nil {
		t.Fatalf("blob .env json: %v", err)
	}
	if deniedPayload["error"] != "not found" {
		t.Fatalf("blob .env error = %q", deniedPayload["error"])
	}
}

func TestWorkspaceDocument(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	rec := fx.get(fx.operator, "/api/v1/workspace", fx.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	body := rec.Body.String()
	if strings.Contains(body, fx.root) || strings.Contains(body, `"root_path"`) || strings.Contains(body, fx.token) || strings.Contains(body, fx.hash) {
		t.Fatalf("workspace JSON leaks the root, the token, or the hash")
	}
	var payload struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Branch string `json:"branch"`
		Head   string `json:"head"`
		Dirty  bool   `json:"dirty"`
		Policy struct {
			HonorGitignore bool     `json:"honor_gitignore"`
			MaxFileBytes   int64    `json:"max_file_bytes"`
			Binary         string   `json:"binary"`
			Rules          []string `json:"rules"`
		} `json:"policy"`
		Capability struct {
			Scope     string `json:"scope"`
			ExpiresAt string `json:"expires_at"`
		} `json:"capability"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("workspace json: %v", err)
	}
	if payload.ID != fx.ws.ID || payload.Name != "local-notes" {
		t.Fatalf("id = %q name = %q", payload.ID, payload.Name)
	}
	if payload.Branch != "main" || payload.Head != gitHead(t, fx.root) || payload.Dirty {
		t.Fatalf("branch = %q head = %q dirty = %v", payload.Branch, payload.Head, payload.Dirty)
	}
	if !payload.Policy.HonorGitignore || payload.Policy.MaxFileBytes != 1048576 || payload.Policy.Binary != "deny" {
		t.Fatalf("policy = %+v", payload.Policy)
	}
	wantRules := []string{"clean", "mandatory-deny", "gitignore", "operator", "symlink", "size", "binary", "secretscan"}
	if len(payload.Policy.Rules) != len(wantRules) {
		t.Fatalf("rules = %#v", payload.Policy.Rules)
	}
	for i := range wantRules {
		if payload.Policy.Rules[i] != wantRules[i] {
			t.Fatalf("rules = %#v", payload.Policy.Rules)
		}
	}
	expires, err := time.Parse(time.RFC3339, payload.Capability.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at: %v", err)
	}
	if payload.Capability.Scope != "read" || !expires.Equal(fx.cap.ExpiresAt.UTC().Truncate(time.Second)) {
		t.Fatalf("capability scope = %q expires_at = %s", payload.Capability.Scope, payload.Capability.ExpiresAt)
	}
}

func TestWorkspaceSearch(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	q := url.Values{}
	q.Set("q", "package")
	q.Set("path", "notes")
	rec := fx.get(fx.operator, "/api/v1/search?"+q.Encode(), fx.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	var payload struct {
		Matches []struct {
			Path    string `json:"path"`
			Line    int    `json:"line"`
			Snippet string `json:"snippet"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("search json: %v", err)
	}
	if len(payload.Matches) != 1 || payload.Matches[0].Path != "notes/a.go" || payload.Matches[0].Line != 1 || payload.Matches[0].Snippet != "package notes" {
		t.Fatalf("matches = %+v", payload.Matches)
	}

	regex := url.Values{}
	regex.Set("q", "hel+o")
	regex.Set("regex", "1")
	regex.Set("max", "5")
	regexRec := fx.get(fx.operator, "/api/v1/search?"+regex.Encode(), fx.token)
	if regexRec.Code != http.StatusOK {
		t.Fatalf("regex search status = %d body = %s", regexRec.Code, redactWorkspace(regexRec.Body.String(), fx))
	}
	var regexPayload struct {
		Matches []struct {
			Path    string `json:"path"`
			Snippet string `json:"snippet"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(regexRec.Body.Bytes(), &regexPayload); err != nil {
		t.Fatalf("regex search json: %v", err)
	}
	if len(regexPayload.Matches) != 1 || regexPayload.Matches[0].Path != "README.md" || regexPayload.Matches[0].Snippet != "hello" {
		t.Fatalf("regex matches = %+v", regexPayload.Matches)
	}

	bad := url.Values{}
	bad.Set("q", "(")
	bad.Set("regex", "1")
	badRec := fx.get(fx.operator, "/api/v1/search?"+bad.Encode(), fx.token)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("bad regex status = %d", badRec.Code)
	}
	if strings.Contains(badRec.Body.String(), fx.root) {
		t.Fatalf("bad regex body contains the workspace root")
	}
	var badPayload map[string]string
	if err := json.Unmarshal(badRec.Body.Bytes(), &badPayload); err != nil {
		t.Fatalf("bad regex json: %v", err)
	}
	if badPayload["error"] != "invalid search" {
		t.Fatalf("bad regex error = %q", badPayload["error"])
	}
}

func TestWorkspaceStatus(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	if err := os.WriteFile(filepath.Join(fx.root, "extra.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("write extra.txt: %v", err)
	}
	rec := fx.get(fx.operator, "/api/v1/status", fx.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	body := rec.Body.String()
	if strings.Contains(body, fx.root) {
		t.Fatalf("status JSON contains the workspace root")
	}
	var payload struct {
		Branch  string `json:"branch"`
		Head    string `json:"head"`
		Dirty   bool   `json:"dirty"`
		Entries []struct {
			Path string `json:"path"`
			Code string `json:"code"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("status json: %v", err)
	}
	if payload.Branch != "main" || payload.Head != gitHead(t, fx.root) || !payload.Dirty {
		t.Fatalf("branch = %q head = %q dirty = %v", payload.Branch, payload.Head, payload.Dirty)
	}
	if len(payload.Entries) != 1 || payload.Entries[0].Path != "extra.txt" || payload.Entries[0].Code != "??" {
		t.Fatalf("entries = %+v", payload.Entries)
	}
}

func TestWorkspaceBearerLogOmitsToken(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	rec := fx.get(fx.operator, "/api/v1/workspace", fx.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace status = %d", rec.Code)
	}
	logged := fx.log.String()
	if !strings.Contains(logged, "http_request") {
		t.Fatalf("access log = %q", logged)
	}
	if strings.Contains(logged, fx.token) || strings.Contains(logged, fx.hash) || strings.Contains(logged, "Authorization") {
		t.Fatalf("access log contains the bearer token, its hash, or the Authorization header")
	}
}

func TestWorkspaceMissingBearerIsNotFound(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	missing := fx.get(fx.operator, "/api/v1/blob?path=README.md", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing bearer status = %d", missing.Code)
	}
	authed := fx.get(fx.operator, "/api/v1/blob?path=README.md", fx.token)
	if authed.Code != http.StatusOK {
		t.Fatalf("bearer blob status = %d", authed.Code)
	}
}

func TestWorkspaceUnknownBearerIsNotFound(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	unknown := fx.get(fx.operator, "/api/v1/tree", "not-the-capability")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown bearer status = %d", unknown.Code)
	}
	if strings.Contains(unknown.Body.String(), fx.root) || strings.Contains(unknown.Body.String(), "not-the-capability") {
		t.Fatalf("unknown bearer body leaks the workspace or the token")
	}
	authed := fx.get(fx.operator, "/api/v1/tree", fx.token)
	if authed.Code != http.StatusOK {
		t.Fatalf("known bearer tree status = %d", authed.Code)
	}
}

func TestWorkspaceExpiredCapabilityIsNotFound(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	raw, hash, prefix, err := publish.NewToken()
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}
	now := time.Now().UTC()
	if _, err := fx.st.CreateCapability(t.Context(), fx.ws.ID, hash, prefix, "read", now.Add(-time.Minute), now); err != nil {
		t.Fatalf("create capability: %v", err)
	}
	rec := fx.get(fx.operator, "/api/v1/workspace", raw)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expired capability status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), raw) {
		t.Fatalf("expired capability body contains the bearer token")
	}
}

func TestWorkspaceRevokedCapabilityIsNotFound(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	if err := fx.st.RevokeCapability(t.Context(), fx.cap.ID, time.Now().UTC()); err != nil {
		t.Fatalf("revoke capability: %v", err)
	}
	rec := fx.get(fx.operator, "/api/v1/workspace", fx.token)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoked capability status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), fx.token) {
		t.Fatalf("revoked capability body contains the bearer token")
	}
}

func TestWorkspaceReadScope(t *testing.T) {
	if !workspaceReadScope("read") {
		t.Fatalf("read scope rejected")
	}
	if !workspaceReadScope("propose") {
		t.Fatalf("propose scope rejected")
	}
	if !workspaceReadScope("apply") {
		t.Fatalf("apply scope rejected")
	}
	if workspaceReadScope("") {
		t.Fatalf("empty scope allowed")
	}
	if workspaceReadScope("admin") {
		t.Fatalf("admin scope allowed")
	}
}

func TestWorkspaceProposeAndApplyCanRead(t *testing.T) {
	propose := newWorkspaceFixture(t, "propose")
	proposeRec := propose.get(propose.operator, "/api/v1/workspace", propose.token)
	if proposeRec.Code != http.StatusOK {
		t.Fatalf("propose status = %d", proposeRec.Code)
	}
	apply := newWorkspaceFixture(t, "apply")
	applyRec := apply.get(apply.operator, "/api/v1/status", apply.token)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply status = %d", applyRec.Code)
	}
}

func TestGuestMuxServesWorkspaceRead(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	workspaceRec := fx.get(fx.guest, "/api/v1/workspace", fx.token)
	if workspaceRec.Code != http.StatusOK {
		t.Fatalf("guest workspace status = %d", workspaceRec.Code)
	}
	treeRec := fx.get(fx.guest, "/api/v1/tree", fx.token)
	if treeRec.Code != http.StatusOK {
		t.Fatalf("guest tree status = %d", treeRec.Code)
	}
	blobRec := fx.get(fx.guest, "/api/v1/blob?path=README.md", fx.token)
	if blobRec.Code != http.StatusOK {
		t.Fatalf("guest blob status = %d", blobRec.Code)
	}
	searchRec := fx.get(fx.guest, "/api/v1/search?q=hello", fx.token)
	if searchRec.Code != http.StatusOK {
		t.Fatalf("guest search status = %d", searchRec.Code)
	}
	statusRec := fx.get(fx.guest, "/api/v1/status", fx.token)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("guest status status = %d", statusRec.Code)
	}
	guestHealth := fx.get(fx.guest, "/api/v1/health", "")
	if guestHealth.Code != http.StatusNotFound {
		t.Fatalf("guest health status = %d", guestHealth.Code)
	}
	operatorHealth := fx.get(fx.operator, "/api/v1/health", "")
	if operatorHealth.Code != http.StatusOK {
		t.Fatalf("operator health status = %d", operatorHealth.Code)
	}
}

func TestWorkspaceMissingRootUsesFixedError(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	if err := os.RemoveAll(fx.root); err != nil {
		t.Fatalf("remove workspace: %v", err)
	}
	rec := fx.get(fx.operator, "/api/v1/tree", fx.token)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("missing root status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, fx.root) || strings.Contains(body, fx.token) {
		t.Fatalf("missing root body leaks the workspace or the token")
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("missing root json: %v", err)
	}
	if payload["error"] != "workspace could not be read" {
		t.Fatalf("missing root error = %q", payload["error"])
	}
}

type workspaceFixture struct {
	operator http.Handler
	guest    http.Handler
	st       *store.Store
	root     string
	token    string
	hash     string
	ws       store.Workspace
	cap      store.Capability
	log      *bytes.Buffer
}

func newWorkspaceFixture(t *testing.T, scope string) workspaceFixture {
	t.Helper()
	root := initWorkspaceRepo(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()
	ws, err := st.CreateWorkspace(ctx, "local-notes", root, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	raw, hash, prefix, err := publish.NewToken()
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}
	now := time.Now().UTC()
	capability, err := st.CreateCapability(ctx, ws.ID, hash, prefix, scope, now.Add(time.Hour), now)
	if err != nil {
		t.Fatalf("create capability: %v", err)
	}
	var log bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	cfg := config.Default()
	cfg.Demo = true
	hub := publish.New(st, github.NewDemo(), secretscan.New(secretscan.Options{ScanContent: true}), true)
	deps := Dependencies{
		Store:    st,
		Hub:      hub,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	}
	return workspaceFixture{
		operator: NewHandler(cfg, logger, "test", deps),
		guest:    NewGuestHandler(cfg, logger, "test", deps),
		st:       st,
		root:     root,
		token:    raw,
		hash:     hash,
		ws:       ws,
		cap:      capability,
		log:      &log,
	}
}

func (f workspaceFixture) get(handler http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func redactWorkspace(body string, fx workspaceFixture) string {
	body = strings.ReplaceAll(body, fx.token, "[redacted]")
	body = strings.ReplaceAll(body, fx.hash, "[redacted]")
	body = strings.ReplaceAll(body, fx.root, "[root]")
	return body
}

func hashBytes(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func initWorkspaceRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("git is required")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o755); err != nil {
		t.Fatalf("mkdir notes: %v", err)
	}
	writeWorkspaceFile(t, filepath.Join(dir, "README.md"), "hello\n")
	writeWorkspaceFile(t, filepath.Join(dir, "notes", "a.go"), "package notes\n")
	writeWorkspaceFile(t, filepath.Join(dir, ".gitignore"), "ignored.txt\n")
	writeWorkspaceFile(t, filepath.Join(dir, "ignored.txt"), "hidden\n")
	writeWorkspaceFile(t, filepath.Join(dir, ".env"), "SECRET=1\n")
	gitWorkspace(t, dir, "init", "-b", "main")
	gitWorkspace(t, dir, "add", "README.md", "notes/a.go", ".gitignore")
	gitWorkspace(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}

func writeWorkspaceFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", filepath.Base(path), err)
	}
}

func gitHead(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(gitWorkspace(t, dir, "rev-parse", "HEAD"))
}

func gitWorkspace(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = workspaceGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

func workspaceGitEnv() []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
}
