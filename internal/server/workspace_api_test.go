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

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestWriteScopeReadRecordsAudit(t *testing.T) {
	readFX := newWorkspaceFixture(t, "read")
	readRec := readFX.get(readFX.operator, "/api/v1/blob?path=README.md", readFX.token)
	if readRec.Code != http.StatusOK {
		t.Fatalf("read blob status = %d", readRec.Code)
	}
	readEvents, err := readFX.st.ListAudit(t.Context(), 10)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(readEvents) != 0 {
		t.Fatalf("read scope audited a bearer read: %+v", readEvents)
	}

	fx := newWorkspaceFixture(t, "propose")
	rec := fx.get(fx.operator, "/api/v1/blob?path=README.md", fx.token)
	if rec.Code != http.StatusOK {
		t.Fatalf("propose blob status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	events, err := fx.st.ListAudit(t.Context(), 10)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) != 1 || events[0].Action != "read" || events[0].WorkspaceID != fx.ws.ID || events[0].Path != "README.md" {
		t.Fatalf("audit = %+v", events)
	}
	if strings.Contains(events[0].Path, fx.root) || strings.Contains(events[0].Path, fx.token) || strings.Contains(events[0].Path, "hello") {
		t.Fatalf("audit stored the root, token, or file bytes: %+v", events[0])
	}
}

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
	raw, hash, prefix, err := capability.NewToken()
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

func TestChangesetProposeStageValidateDiff(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	original := readRepoFileHTTP(t, fx.root, "README.md")
	readmeHash := hashBytes(t, original)

	created := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets", fx.token, map[string]any{})
	if created.Code != http.StatusOK {
		t.Fatalf("create status = %d body = %s", created.Code, redactWorkspace(created.Body.String(), fx))
	}
	var opened struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &opened); err != nil {
		t.Fatalf("create json: %v", err)
	}
	if opened.Status != "open" || opened.ID == "" {
		t.Fatalf("create = %+v", opened)
	}
	expires, err := time.Parse(time.RFC3339, opened.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at: %v", err)
	}
	life := time.Until(expires)
	if life < 23*time.Hour || life > 24*time.Hour+time.Minute {
		t.Fatalf("default ttl = %s", life)
	}
	stageDir := filepath.Join(fx.dataDir, "staging", opened.ID)
	info, err := os.Stat(stageDir)
	if err != nil {
		t.Fatalf("stat staging: %v", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("staging mode = %o", info.Mode().Perm())
	}
	stageRel, err := filepath.Rel(fx.root, stageDir)
	if err != nil || !strings.HasPrefix(stageRel, "..") {
		t.Fatalf("staging dir is inside the work tree")
	}

	tooLong := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets", fx.token, map[string]any{"ttl_seconds": 7*24*3600 + 1})
	if tooLong.Code != http.StatusBadRequest {
		t.Fatalf("ttl max status = %d body = %s", tooLong.Code, redactWorkspace(tooLong.Body.String(), fx))
	}
	if strings.Contains(tooLong.Body.String(), fx.root) || strings.Contains(tooLong.Body.String(), fx.token) {
		t.Fatalf("ttl error leaks the workspace or the token")
	}

	denied := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":        ".env",
		"operation":   "replace",
		"base_sha256": hashBytes(t, []byte("SECRET=1\n")),
		"content":     "SECRET=2\n",
	})
	if denied.Code != http.StatusUnprocessableEntity {
		t.Fatalf(".env status = %d body = %s", denied.Code, redactWorkspace(denied.Body.String(), fx))
	}
	deniedBody := denied.Body.String()
	if strings.Contains(deniedBody, fx.root) || strings.Contains(deniedBody, fx.token) || strings.Contains(deniedBody, "SECRET") {
		t.Fatalf(".env response leaks the workspace, the token, or the file")
	}
	var deniedPayload map[string]string
	if err := json.Unmarshal(denied.Body.Bytes(), &deniedPayload); err != nil {
		t.Fatalf(".env json: %v", err)
	}
	if deniedPayload["code"] != "mandatory-deny" || deniedPayload["path"] != ".env" {
		t.Fatalf(".env payload = %+v", deniedPayload)
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, ".env"), []byte("SECRET=1\n")) {
		t.Fatalf(".env was modified")
	}

	mismatch := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":        "README.md",
		"operation":   "replace",
		"base_sha256": strings.Repeat("ab", 32),
		"content":     "staged\n",
	})
	if mismatch.Code != http.StatusOK {
		t.Fatalf("stage mismatch status = %d body = %s", mismatch.Code, redactWorkspace(mismatch.Body.String(), fx))
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("stage wrote README.md")
	}
	badValidate := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+opened.ID+"/validate", fx.token, map[string]any{})
	if badValidate.Code != http.StatusConflict {
		t.Fatalf("validate mismatch status = %d body = %s", badValidate.Code, redactWorkspace(badValidate.Body.String(), fx))
	}
	if strings.Contains(badValidate.Body.String(), fx.root) || strings.Contains(badValidate.Body.String(), fx.token) {
		t.Fatalf("conflict leaks the workspace or the token")
	}
	var conflict struct {
		Path          string `json:"path"`
		CurrentSHA256 string `json:"current_sha256"`
	}
	if err := json.Unmarshal(badValidate.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("conflict json: %v", err)
	}
	if conflict.Path != "README.md" || conflict.CurrentSHA256 != readmeHash {
		t.Fatalf("conflict = %+v", conflict)
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("conflict wrote README.md")
	}

	replaced := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":        "README.md",
		"operation":   "replace",
		"base_sha256": readmeHash,
		"content":     "goodbye\n",
	})
	if replaced.Code != http.StatusOK {
		t.Fatalf("replace status = %d body = %s", replaced.Code, redactWorkspace(replaced.Body.String(), fx))
	}
	createdFile := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":      "notes/draft.txt",
		"operation": "create",
		"content":   "draft\n",
	})
	if createdFile.Code != http.StatusOK {
		t.Fatalf("create file status = %d body = %s", createdFile.Code, redactWorkspace(createdFile.Body.String(), fx))
	}
	if _, statErr := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("create file wrote the work tree: %v", statErr)
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("replace wrote README.md")
	}

	validated := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+opened.ID+"/validate", fx.token, map[string]any{})
	if validated.Code != http.StatusOK {
		t.Fatalf("validate status = %d body = %s", validated.Code, redactWorkspace(validated.Body.String(), fx))
	}
	var validatedBody struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(validated.Body.Bytes(), &validatedBody); err != nil {
		t.Fatalf("validate json: %v", err)
	}
	if validatedBody.Status != "validated" {
		t.Fatalf("validated status = %q", validatedBody.Status)
	}
	if _, statErr := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("validate wrote the work tree: %v", statErr)
	}

	diffRec := fx.send(fx.guest, http.MethodGet, "/api/v1/changesets/"+opened.ID+"/diff", fx.token, nil)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("diff status = %d body = %s", diffRec.Code, redactWorkspace(diffRec.Body.String(), fx))
	}
	diffBody := diffRec.Body.String()
	if strings.Contains(diffBody, fx.root) || strings.Contains(diffBody, fx.token) {
		t.Fatalf("diff leaks the workspace or the token")
	}
	var diffPayload struct {
		Diff string `json:"diff"`
	}
	if err := json.Unmarshal(diffRec.Body.Bytes(), &diffPayload); err != nil {
		t.Fatalf("diff json: %v", err)
	}
	if !strings.Contains(diffPayload.Diff, "notes/draft.txt") || !strings.Contains(diffPayload.Diff, "\n+draft\n") {
		t.Fatalf("diff = %q", diffPayload.Diff)
	}
	if !strings.Contains(diffPayload.Diff, "README.md") || !strings.Contains(diffPayload.Diff, "\n-hello\n") || !strings.Contains(diffPayload.Diff, "\n+goodbye\n") {
		t.Fatalf("diff = %q", diffPayload.Diff)
	}

	reader := newWorkspaceFixture(t, "read")
	forbidden := reader.send(reader.operator, http.MethodPost, "/api/v1/changesets", reader.token, map[string]any{})
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("read create status = %d", forbidden.Code)
	}
	for _, target := range []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/api/v1/changesets/" + opened.ID + "/files"},
		{http.MethodPost, "/api/v1/changesets/" + opened.ID + "/validate"},
		{http.MethodGet, "/api/v1/changesets/" + opened.ID + "/diff"},
		{http.MethodDelete, "/api/v1/changesets/" + opened.ID},
	} {
		rec := reader.send(reader.guest, target.method, target.path, reader.token, map[string]any{})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("read %s %s status = %d", target.method, target.path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), reader.root) || strings.Contains(rec.Body.String(), reader.token) || strings.Contains(rec.Body.String(), fx.root) {
			t.Fatalf("read %s body leaks a workspace or the token", target.method)
		}
	}

	otherRoot := initWorkspaceRepo(t)
	otherWS, err := fx.st.CreateWorkspace(t.Context(), "other", otherRoot, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create other workspace: %v", err)
	}
	otherRaw, otherHash, otherPrefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("mint other token: %v", err)
	}
	now := time.Now().UTC()
	if _, err := fx.st.CreateCapability(t.Context(), otherWS.ID, otherHash, otherPrefix, "propose", now.Add(time.Hour), now); err != nil {
		t.Fatalf("create other capability: %v", err)
	}
	foreign := fx.send(fx.operator, http.MethodGet, "/api/v1/changesets/"+opened.ID+"/diff", otherRaw, nil)
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign diff status = %d body = %s", foreign.Code, redactWorkspace(foreign.Body.String(), fx))
	}
	foreignBody := foreign.Body.String()
	if strings.Contains(foreignBody, fx.root) || strings.Contains(foreignBody, otherRoot) || strings.Contains(foreignBody, fx.token) || strings.Contains(foreignBody, otherRaw) {
		t.Fatalf("foreign diff leaks a workspace or a token")
	}

	apply := newWorkspaceFixture(t, "apply")
	applyRec := apply.send(apply.guest, http.MethodPost, "/api/v1/changesets", apply.token, map[string]any{"ttl_seconds": 3600})
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply create status = %d body = %s", applyRec.Code, redactWorkspace(applyRec.Body.String(), apply))
	}

	removed := fx.send(fx.operator, http.MethodDelete, "/api/v1/changesets/"+opened.ID, fx.token, nil)
	if removed.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body = %s", removed.Code, redactWorkspace(removed.Body.String(), fx))
	}
	if _, statErr := os.Stat(stageDir); !os.IsNotExist(statErr) {
		t.Fatalf("staging dir remains: %v", statErr)
	}
	gone := fx.send(fx.operator, http.MethodGet, "/api/v1/changesets/"+opened.ID+"/diff", fx.token, nil)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("deleted diff status = %d", gone.Code)
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("README.md changed after delete")
	}
	if _, statErr := os.Stat(filepath.Join(fx.root, "notes", "draft.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("draft.txt exists after delete: %v", statErr)
	}
}

func TestChangesetDoesNotDiscloseHiddenBytes(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	secret := []byte("aws AKIAIOSFODNN7EXAMPLE\n")
	if err := os.WriteFile(filepath.Join(fx.root, "notes", "keys.txt"), secret, 0o644); err != nil {
		t.Fatalf("write keys.txt: %v", err)
	}
	blob := fx.get(fx.operator, "/api/v1/blob?path=notes/keys.txt", fx.token)
	if blob.Code != http.StatusNotFound {
		t.Fatalf("blob status = %d", blob.Code)
	}

	created := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets", fx.token, map[string]any{})
	if created.Code != http.StatusOK {
		t.Fatalf("create status = %d body = %s", created.Code, redactWorkspace(created.Body.String(), fx))
	}
	var opened struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &opened); err != nil {
		t.Fatalf("create json: %v", err)
	}
	staged := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":        "notes/keys.txt",
		"operation":   "replace",
		"base_sha256": strings.Repeat("ab", 32),
		"content":     "replaced\n",
	})
	if staged.Code != http.StatusOK {
		t.Fatalf("stage status = %d body = %s", staged.Code, redactWorkspace(staged.Body.String(), fx))
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "notes/keys.txt"), secret) {
		t.Fatalf("stage wrote keys.txt")
	}

	validated := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+opened.ID+"/validate", fx.token, map[string]any{})
	assertHiddenFileResponse(t, fx, validated, secret)
	diffRec := fx.send(fx.guest, http.MethodGet, "/api/v1/changesets/"+opened.ID+"/diff", fx.token, nil)
	assertHiddenFileResponse(t, fx, diffRec, secret)
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "notes/keys.txt"), secret) {
		t.Fatalf("validate or diff wrote keys.txt")
	}
}

func TestPathTokenCreatesChangeset(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	created := fx.send(fx.guest, http.MethodPost, "/s/"+fx.token+"/api/v1/changesets", "", map[string]any{})
	if created.Code != http.StatusOK {
		t.Fatalf("create status = %d body = %s", created.Code, redactWorkspace(created.Body.String(), fx))
	}
	if !strings.Contains(created.Body.String(), `"id"`) {
		t.Fatalf("create body = %s", redactWorkspace(created.Body.String(), fx))
	}
	tree := fx.send(fx.guest, http.MethodGet, "/s/"+fx.token+"/api/v1/tree", "", nil)
	if tree.Code != http.StatusOK {
		t.Fatalf("tree status = %d body = %s", tree.Code, redactWorkspace(tree.Body.String(), fx))
	}
	if strings.Contains(fx.log.String(), fx.token) {
		t.Fatal("access log contains the path token")
	}
	reader := newWorkspaceFixture(t, "read")
	denied := reader.send(reader.guest, http.MethodPost, "/s/"+reader.token+"/api/v1/changesets", "", map[string]any{})
	if denied.Code != http.StatusForbidden {
		t.Fatalf("read create status = %d", denied.Code)
	}
}

func assertHiddenFileResponse(t *testing.T, fx workspaceFixture, rec *httptest.ResponseRecorder, secret []byte) {
	t.Helper()
	body := rec.Body.String()
	sum := hashBytes(t, secret)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d body = %s", rec.Code, redactWorkspace(body, fx))
	}
	if strings.Contains(body, "AKIA") || strings.Contains(body, "current_sha256") || strings.Contains(body, sum) || strings.Contains(body, string(secret)) || strings.Contains(body, fx.root) || strings.Contains(body, fx.token) {
		t.Fatalf("response discloses the hidden file, its hash, the root, or the token")
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(payload) != 1 || payload["error"] != "not found" {
		t.Fatalf("payload = %+v", payload)
	}
}

type workspaceFixture struct {
	operator http.Handler
	guest    http.Handler
	st       *store.Store
	root     string
	dataDir  string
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
	raw, hash, prefix, err := capability.NewToken()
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
	dataDir := t.TempDir()
	cfg.Storage.DataDir = dataDir
	deps := Dependencies{
		Store:    st,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	}
	return workspaceFixture{
		operator: NewHandler(cfg, logger, "test", deps),
		guest:    NewGuestHandler(cfg, logger, "test", deps),
		st:       st,
		root:     root,
		dataDir:  dataDir,
		token:    raw,
		hash:     hash,
		ws:       ws,
		cap:      capability,
		log:      &log,
	}
}

func (f workspaceFixture) send(handler http.Handler, method, path, token string, payload any) *httptest.ResponseRecorder {
	var body *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			panic(err)
		}
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	req := newOperatorRequest(method, path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func readRepoFileHTTP(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

func (f workspaceFixture) get(handler http.Handler, path, token string) *httptest.ResponseRecorder {
	req := newOperatorRequest(http.MethodGet, path, nil)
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
