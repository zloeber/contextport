package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestChangesetProposeApplyRequiresApproval(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	original := readRepoFileHTTP(t, fx.root, "README.md")
	id := openValidatedReplace(t, fx, "goodbye\n")

	for _, handler := range []http.Handler{fx.operator, fx.guest} {
		rec := fx.send(handler, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("unapproved apply status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
		}
		if strings.Contains(rec.Body.String(), fx.root) || strings.Contains(rec.Body.String(), fx.token) {
			t.Fatalf("unapproved apply leaks the workspace or the token")
		}
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("unapproved apply wrote README.md")
	}

	guestApprove := fx.send(fx.guest, http.MethodPost, "/changesets/"+id+"/approve", fx.token, nil)
	if guestApprove.Code != http.StatusNotFound {
		t.Fatalf("guest approve status = %d", guestApprove.Code)
	}
	bearer := fx.postForm(fx.operator, "/changesets/"+id+"/approve", nil, url.Values{"csrf": {"nope"}}, fx.token)
	if bearer.Code != http.StatusUnauthorized {
		t.Fatalf("bearer approve status = %d body = %s", bearer.Code, redactWorkspace(bearer.Body.String(), fx))
	}
	loaded, err := fx.st.GetChangeset(t.Context(), id, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.ApprovedAt != nil {
		t.Fatal("bearer token approved the change set")
	}

	cookie, csrf := operatorSession(t, fx)
	approved := fx.postForm(fx.operator, "/changesets/"+id+"/approve", cookie, url.Values{"csrf": {csrf}, "digest": {stagedDigest(t, fx, id)}}, "")
	if approved.Code != http.StatusSeeOther {
		t.Fatalf("approve status = %d body = %s", approved.Code, redactWorkspace(approved.Body.String(), fx))
	}
	loaded, err = fx.st.GetChangeset(t.Context(), id, fx.ws.ID)
	if err != nil {
		t.Fatalf("get approved: %v", err)
	}
	if loaded.ApprovedAt == nil || loaded.Status != "approved" {
		t.Fatalf("approved changeset = %+v", loaded)
	}

	applied := fx.send(fx.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	if applied.Code != http.StatusOK {
		t.Fatalf("approved apply status = %d body = %s", applied.Code, redactWorkspace(applied.Body.String(), fx))
	}
	assertAppliedREADME(t, fx, applied, "goodbye\n")
}

func TestChangesetRestageClearsApproval(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	original := readRepoFileHTTP(t, fx.root, "README.md")
	id := openValidatedReplace(t, fx, "goodbye\n")
	cookie, csrf := operatorSession(t, fx)
	approved := fx.postForm(fx.operator, "/changesets/"+id+"/approve", cookie, url.Values{"csrf": {csrf}, "digest": {stagedDigest(t, fx, id)}}, "")
	if approved.Code != http.StatusSeeOther {
		t.Fatalf("approve status = %d body = %s", approved.Code, redactWorkspace(approved.Body.String(), fx))
	}
	restaged := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+id+"/files", fx.token, map[string]any{
		"path":        "README.md",
		"operation":   "replace",
		"base_sha256": hashBytes(t, original),
		"content":     "other\n",
	})
	if restaged.Code != http.StatusOK {
		t.Fatalf("restage status = %d body = %s", restaged.Code, redactWorkspace(restaged.Body.String(), fx))
	}
	applied := fx.send(fx.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	if applied.Code != http.StatusForbidden {
		t.Fatalf("restaged apply status = %d body = %s", applied.Code, redactWorkspace(applied.Body.String(), fx))
	}
	if !bytes.Equal(readRepoFileHTTP(t, fx.root, "README.md"), original) {
		t.Fatalf("restaged apply wrote README.md")
	}
}

func TestChangesetApplyScopeFromValidated(t *testing.T) {
	fx := newWorkspaceFixture(t, "apply")
	id := openValidatedReplace(t, fx, "goodbye\n")
	loaded, err := fx.st.GetChangeset(t.Context(), id, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "validated" || loaded.ApprovedAt != nil {
		t.Fatalf("changeset = %+v", loaded)
	}
	rec := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	assertAppliedREADME(t, fx, rec, "goodbye\n")
	if _, statErr := os.Stat(filepath.Join(fx.dataDir, "staging", id)); !os.IsNotExist(statErr) {
		t.Fatalf("staging dir remains: %v", statErr)
	}
}

func TestChangesetApplyConflictWritesNothing(t *testing.T) {
	fx := newWorkspaceFixture(t, "apply")
	id := openValidatedReplace(t, fx, "goodbye\n")
	if err := os.WriteFile(filepath.Join(fx.root, "README.md"), []byte("mutated\n"), 0o644); err != nil {
		t.Fatalf("mutate: %v", err)
	}
	rec := fx.send(fx.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d body = %s", rec.Code, redactWorkspace(rec.Body.String(), fx))
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json: %v", err)
	}
	if payload["error"] != "conflict" || payload["current_sha256"] != hashBytes(t, []byte("mutated\n")) || payload["path"] != "README.md" {
		t.Fatalf("payload = %+v", payload)
	}
	if payload["rolled_back"] == "true" || strings.Contains(rec.Body.String(), "goodbye") || strings.Contains(rec.Body.String(), fx.root) {
		t.Fatalf("conflict response = %s", redactWorkspace(rec.Body.String(), fx))
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != "mutated\n" {
		t.Fatalf("README.md = %q", readRepoFileHTTP(t, fx.root, "README.md"))
	}
}

func TestChangesetApplyHiddenFileWritesNothing(t *testing.T) {
	fx := newWorkspaceFixture(t, "apply")
	id := openValidatedReplace(t, fx, "goodbye\n")
	secret := []byte("aws AKIAIOSFODNN7EXAMPLE\n")
	if err := os.WriteFile(filepath.Join(fx.root, "README.md"), secret, 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	rec := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	assertHiddenFileResponse(t, fx, rec, secret)
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != string(secret) {
		t.Fatalf("hidden file was written")
	}
}

func TestChangesetApplyReadAndForeignCapabilities(t *testing.T) {
	fx := newWorkspaceFixture(t, "apply")
	id := openValidatedReplace(t, fx, "goodbye\n")
	original := readRepoFileHTTP(t, fx.root, "README.md")

	reader := newWorkspaceFixture(t, "read")
	forbidden := reader.send(reader.operator, http.MethodPost, "/api/v1/changesets/"+id+"/apply", reader.token, map[string]any{})
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("read apply status = %d body = %s", forbidden.Code, redactWorkspace(forbidden.Body.String(), reader))
	}

	unknown := fx.send(fx.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", "not-the-capability", map[string]any{})
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown apply status = %d", unknown.Code)
	}
	if strings.Contains(unknown.Body.String(), "not-the-capability") || strings.Contains(unknown.Body.String(), fx.root) {
		t.Fatalf("unknown apply leaks the token or the workspace")
	}

	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("mint token: %v", err)
	}
	now := time.Now().UTC()
	if _, err := fx.st.CreateCapability(t.Context(), fx.ws.ID, hash, prefix, "apply", now.Add(-time.Minute), now); err != nil {
		t.Fatalf("create expired capability: %v", err)
	}
	expired := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+id+"/apply", raw, map[string]any{})
	if expired.Code != http.StatusNotFound {
		t.Fatalf("expired apply status = %d", expired.Code)
	}

	if err := fx.st.RevokeCapability(t.Context(), fx.cap.ID, time.Now().UTC()); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revoked := fx.send(fx.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", fx.token, map[string]any{})
	if revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked apply status = %d", revoked.Code)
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
	if _, err := fx.st.CreateCapability(t.Context(), otherWS.ID, otherHash, otherPrefix, "apply", now.Add(time.Hour), now); err != nil {
		t.Fatalf("create other capability: %v", err)
	}
	foreign := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+id+"/apply", otherRaw, map[string]any{})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign apply status = %d body = %s", foreign.Code, redactWorkspace(foreign.Body.String(), fx))
	}
	if strings.Contains(foreign.Body.String(), fx.root) || strings.Contains(foreign.Body.String(), otherRoot) || strings.Contains(foreign.Body.String(), otherRaw) {
		t.Fatalf("foreign apply leaks a workspace or the token")
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != string(original) {
		t.Fatalf("gated apply wrote README.md")
	}
}

func TestWorkspaceACannotReadOrApplyWorkspaceB(t *testing.T) {
	b := newWorkspaceFixture(t, "apply")
	marker := []byte("only-in-workspace-b\n")
	writeWorkspaceFile(t, filepath.Join(b.root, "notes", "marker.txt"), string(marker))
	id := openValidatedReplace(t, b, "from-workspace-b\n")
	readmeB := readRepoFileHTTP(t, b.root, "README.md")

	aRoot := initWorkspaceRepo(t)
	aWS, err := b.st.CreateWorkspace(t.Context(), "workspace-a", aRoot, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create workspace A: %v", err)
	}
	aRaw, aHash, aPrefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("mint workspace A token: %v", err)
	}
	now := time.Now().UTC()
	if _, err := b.st.CreateCapability(t.Context(), aWS.ID, aHash, aPrefix, "apply", now.Add(time.Hour), now); err != nil {
		t.Fatalf("create workspace A capability: %v", err)
	}
	readmeA := readRepoFileHTTP(t, aRoot, "README.md")

	diff := b.send(b.guest, http.MethodGet, "/api/v1/changesets/"+id+"/diff", aRaw, nil)
	if diff.Code != http.StatusNotFound {
		t.Fatalf("workspace A diff status = %d", diff.Code)
	}
	if strings.Contains(diff.Body.String(), "from-workspace-b") || strings.Contains(diff.Body.String(), b.root) || strings.Contains(diff.Body.String(), aRoot) || strings.Contains(diff.Body.String(), aRaw) || strings.Contains(diff.Body.String(), b.token) {
		t.Fatalf("workspace A diff leaks a workspace, a token, or workspace B's change set")
	}

	applied := b.send(b.guest, http.MethodPost, "/api/v1/changesets/"+id+"/apply", aRaw, map[string]any{})
	if applied.Code != http.StatusNotFound {
		t.Fatalf("workspace A apply status = %d", applied.Code)
	}
	if strings.Contains(applied.Body.String(), "from-workspace-b") || strings.Contains(applied.Body.String(), b.root) || strings.Contains(applied.Body.String(), aRoot) || strings.Contains(applied.Body.String(), aRaw) {
		t.Fatalf("workspace A apply leaks a workspace, a token, or workspace B's change set")
	}
	if !bytes.Equal(readRepoFileHTTP(t, b.root, "README.md"), readmeB) {
		t.Fatalf("workspace A apply wrote workspace B's README.md")
	}
	if !bytes.Equal(readRepoFileHTTP(t, b.root, "notes/marker.txt"), marker) {
		t.Fatalf("workspace A apply wrote workspace B's marker")
	}
	if !bytes.Equal(readRepoFileHTTP(t, aRoot, "README.md"), readmeA) {
		t.Fatalf("workspace A apply wrote workspace A's README.md")
	}

	blob := b.send(b.guest, http.MethodGet, "/api/v1/blob?path=notes/marker.txt", aRaw, nil)
	if blob.Code != http.StatusNotFound {
		t.Fatalf("workspace A blob status = %d", blob.Code)
	}
	if strings.Contains(blob.Body.String(), "only-in-workspace-b") || strings.Contains(blob.Body.String(), b.root) || strings.Contains(blob.Body.String(), aRoot) || strings.Contains(blob.Body.String(), aRaw) {
		t.Fatalf("workspace A blob returned workspace B's file")
	}
}

func openValidatedReplace(t *testing.T, fx workspaceFixture, content string) string {
	t.Helper()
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
	original := readRepoFileHTTP(t, fx.root, "README.md")
	staged := fx.send(fx.operator, http.MethodPut, "/api/v1/changesets/"+opened.ID+"/files", fx.token, map[string]any{
		"path":        "README.md",
		"operation":   "replace",
		"base_sha256": hashBytes(t, original),
		"content":     content,
	})
	if staged.Code != http.StatusOK {
		t.Fatalf("stage status = %d body = %s", staged.Code, redactWorkspace(staged.Body.String(), fx))
	}
	validated := fx.send(fx.operator, http.MethodPost, "/api/v1/changesets/"+opened.ID+"/validate", fx.token, map[string]any{})
	if validated.Code != http.StatusOK {
		t.Fatalf("validate status = %d body = %s", validated.Code, redactWorkspace(validated.Body.String(), fx))
	}
	return opened.ID
}

func assertAppliedREADME(t *testing.T, fx workspaceFixture, rec *httptest.ResponseRecorder, content string) {
	t.Helper()
	body := rec.Body.String()
	if strings.Contains(body, fx.root) || strings.Contains(body, fx.token) {
		t.Fatalf("apply response leaks the workspace or the token")
	}
	var payload struct {
		Status     string `json:"status"`
		Diff       string `json:"diff"`
		RolledBack bool   `json:"rolled_back"`
		Files      []struct {
			Path         string `json:"path"`
			Status       string `json:"status"`
			ResultSHA256 string `json:"result_sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("apply json: %v", err)
	}
	want := hashBytes(t, []byte(content))
	if payload.Status != "applied" || payload.RolledBack || len(payload.Files) != 1 {
		t.Fatalf("payload = %+v", payload)
	}
	file := payload.Files[0]
	if file.Path != "README.md" || file.Status != "applied" || file.ResultSHA256 != want {
		t.Fatalf("file = %+v", file)
	}
	if !strings.Contains(payload.Diff, "README.md") || !strings.Contains(payload.Diff, "\n-hello\n") || !strings.Contains(payload.Diff, "\n+"+strings.TrimSuffix(content, "\n")+"\n") {
		t.Fatalf("diff = %q", payload.Diff)
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != content {
		t.Fatalf("README.md = %q", readRepoFileHTTP(t, fx.root, "README.md"))
	}
	info, err := os.Lstat(filepath.Join(fx.root, "README.md"))
	if err != nil {
		t.Fatalf("lstat: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %o", info.Mode())
	}
}

func stagedDigest(t *testing.T, fx workspaceFixture, id string) string {
	t.Helper()
	files, err := fx.st.ListChangesetFiles(t.Context(), id)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	return store.DigestFiles(files)
}

func operatorSession(t *testing.T, fx workspaceFixture) (*http.Cookie, string) {
	t.Helper()
	req := newOperatorRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	fx.operator.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d", rec.Code)
	}
	var cookie *http.Cookie
	for _, item := range rec.Result().Cookies() {
		if item.Name == session.CookieName {
			cookie = item
		}
	}
	if cookie == nil {
		t.Fatal("session cookie missing")
	}
	return cookie, csrfFrom(t, rec.Body.String())
}

func (f workspaceFixture) postForm(handler http.Handler, path string, cookie *http.Cookie, form url.Values, token string) *httptest.ResponseRecorder {
	req := newOperatorRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
