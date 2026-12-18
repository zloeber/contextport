package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestProposalCreateDoesNotApply(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	before := readRepoFileHTTP(t, fx.root, "README.md")
	body := replaceProposal("README.md", hashBytes(t, before), "updated\n")
	rec := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	view := decodeProposal(t, rec.Body.Bytes())
	if view.ID == "" || view.Status != "validated" || view.CurrentValidation != "ok" || view.Eligible {
		t.Fatalf("view = %+v", view)
	}
	if !view.AwaitingApproval {
		t.Fatal("apply capability was treated as waiting for approval")
	}
	if len(view.Files) != 1 || view.Files[0].Operation != "replace" || view.Files[0].BaseSHA256 != hashBytes(t, before) {
		t.Fatalf("files = %+v", view.Files)
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != string(before) {
		t.Fatal("creating a proposal wrote the workspace")
	}
	if strings.Contains(rec.Body.String(), fx.token) || strings.Contains(rec.Body.String(), fx.hash) || strings.Contains(rec.Body.String(), fx.root) {
		t.Fatal("proposal response contains a secret or workspace path")
	}
	if strings.Contains(fx.log.String(), fx.token) || strings.Contains(fx.log.String(), "updated\n") {
		t.Fatal("log contains the token or proposal body")
	}
}

func TestProposalApplyCapabilityCanApplyAfterCreate(t *testing.T) {
	fx := newWorkspaceFixture(t, "apply")
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	created := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("README.md", base, "applied\n"))
	view := decodeProposal(t, created.Body.Bytes())
	if !view.Eligible {
		t.Fatal("an apply capability was not eligible to apply a clean proposal")
	}
	applied := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals/"+view.ID+"/apply", fx.token, map[string]any{})
	if applied.Code != http.StatusOK {
		t.Fatalf("apply status = %d body = %s", applied.Code, applied.Body.String())
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != "applied\n" {
		t.Fatal("apply did not write the proposed bytes")
	}
}

func TestProposalMultipleFilesAndBothTransports(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	payload := map[string]any{
		"title":       "Docs and notes",
		"description": "from the agent",
		"agent_id":    "agent-1",
		"client_type": "http",
		"task_ref":    "task-9",
		"files": []map[string]any{
			{"path": "README.md", "operation": "replace", "base_sha256": base, "content": "multi\n"},
			{"path": "notes/b.go", "operation": "create", "content": "package notes\n"},
		},
	}
	created := fx.send(fx.operator, http.MethodPost, "/api/v1/proposals", fx.token, payload)
	if created.Code != http.StatusOK {
		t.Fatalf("create status = %d body = %s", created.Code, created.Body.String())
	}
	view := decodeProposal(t, created.Body.Bytes())
	if len(view.Files) != 2 || view.BaseRevision == "" || view.EndpointID != fx.cap.ID {
		t.Fatalf("view = %+v", view)
	}
	inspected := fx.send(fx.guest, http.MethodGet, "/s/"+fx.token+"/api/v1/proposals/"+view.ID, "", nil)
	if inspected.Code != http.StatusOK {
		t.Fatalf("path inspect status = %d body = %s", inspected.Code, inspected.Body.String())
	}
	again := decodeProposal(t, inspected.Body.Bytes())
	if again.ID != view.ID || len(again.Files) != 2 || again.Diff == "" {
		t.Fatalf("inspected = %+v", again)
	}
	if _, err := os.Stat(filepath.Join(fx.root, "notes", "b.go")); !os.IsNotExist(err) {
		t.Fatal("create operation wrote notes/b.go before apply")
	}
}

func TestProposalRejectsBadHashExistingTargetAndStaleContent(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	before := changesetCount(t, fx)
	bad := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("README.md", strings.Repeat("ab", 32), "nope\n"))
	if bad.Code != http.StatusConflict {
		t.Fatalf("bad hash status = %d body = %s", bad.Code, bad.Body.String())
	}
	missing := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "missing hash",
		"files": []map[string]any{{"path": "README.md", "operation": "replace", "content": "nope\n"}},
	})
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing hash status = %d body = %s", missing.Code, missing.Body.String())
	}
	exists := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "already there",
		"files": []map[string]any{{"path": "README.md", "operation": "create", "content": "nope\n"}},
	})
	if exists.Code != http.StatusUnprocessableEntity || !strings.Contains(exists.Body.String(), "exists") {
		t.Fatalf("exists status = %d body = %s", exists.Code, exists.Body.String())
	}
	if changesetCount(t, fx) != before {
		t.Fatal("rejected proposals were stored")
	}
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	created := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("README.md", base, "stale\n"))
	view := decodeProposal(t, created.Body.Bytes())
	writeWorkspaceFile(t, filepath.Join(fx.root, "README.md"), "changed-later\n")
	status := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+view.ID+"/status", fx.token, nil)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"current_validation":"conflict"`) {
		t.Fatalf("status = %d body = %s", status.Code, status.Body.String())
	}
	if !strings.Contains(status.Body.String(), base) {
		t.Fatal("workspace edit changed the stored base hash")
	}
	recheck := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals/"+view.ID+"/validate", fx.token, map[string]any{})
	if recheck.Code != http.StatusOK || !strings.Contains(recheck.Body.String(), `"current_validation":"conflict"`) {
		t.Fatalf("validate = %d body = %s", recheck.Code, recheck.Body.String())
	}
	apply := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals/"+view.ID+"/apply", fx.token, map[string]any{})
	if apply.Code != http.StatusForbidden {
		t.Fatalf("propose apply status = %d body = %s", apply.Code, apply.Body.String())
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != "changed-later\n" {
		t.Fatal("a stale or unapproved proposal changed the file")
	}
}

func TestProposalPathAndIgnoreRejections(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	cases := []struct {
		name string
		path string
		op   string
		want string
	}{
		{name: "traversal", path: "../outside.txt", op: "create", want: "clean"},
		{name: "absolute", path: "/etc/passwd", op: "create", want: "clean"},
		{name: "drive", path: "C:/Windows/note.txt", op: "create", want: "clean"},
		{name: "gitignore", path: "ignored.txt", op: "create", want: "gitignore"},
		{name: "env", path: ".env", op: "create", want: "mandatory-deny"},
		{name: "ssh", path: ".ssh/config", op: "create", want: "mandatory-deny"},
		{name: "modules", path: "node_modules/keep.js", op: "create", want: "mandatory-deny"},
	}
	for _, tc := range cases {
		rec := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
			"title": tc.name,
			"files": []map[string]any{{"path": tc.path, "operation": tc.op, "content": "nope\n"}},
		})
		if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s status = %d body = %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	writeWorkspaceFile(t, filepath.Join(fx.root, ".gitignore"), "!.env\n!node_modules/**\n")
	negated := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "negated",
		"files": []map[string]any{{"path": ".env", "operation": "create", "content": "SECRET=1\n"}},
	})
	if negated.Code == http.StatusOK || !strings.Contains(negated.Body.String(), "mandatory-deny") {
		t.Fatalf("negated gitignore status = %d body = %s", negated.Code, negated.Body.String())
	}
	if err := os.MkdirAll(filepath.Join(fx.root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeWorkspaceFile(t, filepath.Join(fx.root, "nested", ".gitignore"), "secret.txt\n")
	nested := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "nested ignore",
		"files": []map[string]any{{"path": "nested/secret.txt", "operation": "create", "content": "hidden\n"}},
	})
	if nested.Code == http.StatusOK || !strings.Contains(nested.Body.String(), "gitignore") {
		t.Fatalf("nested gitignore status = %d body = %s", nested.Code, nested.Body.String())
	}
	if err := os.MkdirAll(filepath.Join(fx.root, "realdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("realdir", filepath.Join(fx.root, "via")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("README.md", filepath.Join(fx.root, "alias.md")); err != nil {
		t.Fatal(err)
	}
	parent := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "symlink parent",
		"files": []map[string]any{{"path": "via/new.txt", "operation": "create", "content": "nope\n"}},
	})
	if parent.Code == http.StatusOK || !strings.Contains(parent.Body.String(), "symlink") {
		t.Fatalf("symlink parent status = %d body = %s", parent.Code, parent.Body.String())
	}
	target := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("alias.md", strings.Repeat("ab", 32), "nope\n"))
	if target.Code == http.StatusOK || !strings.Contains(target.Body.String(), "symlink") {
		t.Fatalf("symlink target status = %d body = %s", target.Code, target.Body.String())
	}
}

func TestProposalPermissionsIsolation(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	denied := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{
		"title": "nope",
		"files": []map[string]any{{"path": "notes/c.txt", "operation": "create", "content": "x\n"}},
	})
	if denied.Code != http.StatusForbidden {
		t.Fatalf("read create status = %d", denied.Code)
	}
	proposeRaw, propose := mintGrant(t, fx, "Propose only", []string{"propose", "inspect_proposals"}, nil, false)
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	created := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", proposeRaw, replaceProposal("README.md", base, "later\n"))
	if created.Code != http.StatusOK {
		t.Fatalf("propose create status = %d body = %s", created.Code, created.Body.String())
	}
	view := decodeProposal(t, created.Body.Bytes())
	apply := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals/"+view.ID+"/apply", proposeRaw, map[string]any{})
	if apply.Code != http.StatusForbidden {
		t.Fatalf("propose apply status = %d body = %s", apply.Code, apply.Body.String())
	}
	otherRaw, _ := mintGrant(t, fx, "Other", []string{"propose", "inspect_proposals"}, nil, false)
	hidden := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+view.ID, otherRaw, nil)
	if hidden.Code != http.StatusNotFound {
		t.Fatalf("cross-endpoint inspect status = %d body = %s", hidden.Code, hidden.Body.String())
	}
	removed := fx.send(fx.guest, http.MethodDelete, "/api/v1/changesets/"+view.ID, otherRaw, nil)
	if removed.Code != http.StatusNotFound {
		t.Fatalf("cross-endpoint delete status = %d", removed.Code)
	}
	still := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+view.ID, proposeRaw, nil)
	if still.Code != http.StatusOK {
		t.Fatalf("owner inspect after foreign delete status = %d", still.Code)
	}
	wideRaw, _ := mintGrant(t, fx, "Wide", []string{"inspect_proposals"}, nil, true)
	seen := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+view.ID, wideRaw, nil)
	if seen.Code != http.StatusOK || !strings.Contains(seen.Body.String(), propose.ID) {
		t.Fatalf("workspace inspect status = %d body = %s", seen.Code, seen.Body.String())
	}
	elevate := fx.send(fx.guest, http.MethodPost, "/endpoints/"+propose.ID+"/permissions", proposeRaw, map[string]any{"perm_apply": "1"})
	if elevate.Code != http.StatusNotFound && elevate.Code != http.StatusMethodNotAllowed {
		t.Fatalf("endpoint self-update status = %d", elevate.Code)
	}
	reloaded, err := fx.st.GetCapability(t.Context(), propose.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Allows("apply") {
		t.Fatal("endpoint elevated its own permissions")
	}
}

func TestProposalIdempotencyAndConcurrentEndpoints(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	firstBody := replaceProposal("README.md", base, "once\n")
	firstBody["idempotency_key"] = "same-key"
	first := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, firstBody)
	second := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, firstBody)
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("replay status %d %d", first.Code, second.Code)
	}
	if decodeProposal(t, first.Body.Bytes()).ID != decodeProposal(t, second.Body.Bytes()).ID {
		t.Fatal("idempotent replay created a second proposal")
	}
	changed := replaceProposal("README.md", base, "twice\n")
	changed["idempotency_key"] = "same-key"
	conflict := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, changed)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "idempotency_conflict") {
		t.Fatalf("idempotency conflict status = %d body = %s", conflict.Code, conflict.Body.String())
	}
	leftRaw, _ := mintGrant(t, fx, "Left", []string{"propose", "inspect_proposals"}, nil, false)
	rightRaw, _ := mintGrant(t, fx, "Right", []string{"propose", "inspect_proposals"}, nil, false)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[string]struct{}{}
	codes := []int{}
	start := make(chan struct{})
	submit := func(token, path, content, key string) {
		defer wg.Done()
		<-start
		body := map[string]any{
			"title":           path,
			"idempotency_key": key,
			"files":           []map[string]any{{"path": path, "operation": "create", "content": content}},
		}
		rec := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", token, body)
		var view proposalResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &view)
		mu.Lock()
		codes = append(codes, rec.Code)
		if view.ID != "" {
			ids[view.ID] = struct{}{}
		}
		mu.Unlock()
	}
	wg.Add(2)
	go submit(leftRaw, "notes/left.txt", "left\n", "left")
	go submit(rightRaw, "notes/right.txt", "right\n", "right")
	close(start)
	wg.Wait()
	if len(ids) != 2 || len(codes) != 2 || codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Fatalf("concurrent codes = %v ids = %d", codes, len(ids))
	}
	left := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", leftRaw, replaceProposal("README.md", base, "left-readme\n"))
	right := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", rightRaw, replaceProposal("README.md", base, "right-readme\n"))
	if left.Code != http.StatusOK || right.Code != http.StatusOK {
		t.Fatalf("competing status %d %d", left.Code, right.Code)
	}
	leftView := decodeProposal(t, left.Body.Bytes())
	rightView := decodeProposal(t, right.Body.Bytes())
	if leftView.ID == rightView.ID {
		t.Fatal("competing proposals collapsed to one id")
	}
	refreshed := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+leftView.ID, leftRaw, nil)
	if refreshed.Code != http.StatusOK || !strings.Contains(refreshed.Body.String(), rightView.ID) || !strings.Contains(right.Body.String(), leftView.ID) {
		t.Fatal("competing proposals did not name each other")
	}
	if leftView.Files[0].BaseSHA256 != base || rightView.Files[0].BaseSHA256 != base {
		t.Fatal("a later proposal rewrote the earlier base hash")
	}
}

func TestProposalRevokeExpireRotateAndPathScope(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	raw, grant := mintGrant(t, fx, "Scoped", []string{"read", "propose", "inspect_proposals"}, []string{"README.md"}, false)
	blob := fx.send(fx.guest, http.MethodGet, "/api/v1/blob?path=notes/a.go", raw, nil)
	if blob.Code != http.StatusNotFound {
		t.Fatalf("restricted blob status = %d body = %s", blob.Code, blob.Body.String())
	}
	allowed := fx.send(fx.guest, http.MethodGet, "/api/v1/blob?path=README.md", raw, nil)
	if allowed.Code != http.StatusOK {
		t.Fatalf("allowed blob status = %d", allowed.Code)
	}
	outside := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", raw, map[string]any{
		"title": "outside prefix",
		"files": []map[string]any{{"path": "notes/c.txt", "operation": "create", "content": "x\n"}},
	})
	if outside.Code == http.StatusOK || !strings.Contains(outside.Body.String(), "path-scope") {
		t.Fatalf("path scope status = %d body = %s", outside.Code, outside.Body.String())
	}
	if err := fx.st.RevokeCapability(t.Context(), grant.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	revoked := fx.send(fx.guest, http.MethodGet, "/api/v1/workspace", raw, nil)
	if revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked status = %d", revoked.Code)
	}
	expiredRaw, _, expiredPrefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := fx.st.CreateCapability(t.Context(), fx.ws.ID, capability.HashToken(expiredRaw), expiredPrefix, "propose", now.Add(-time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	expired := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", expiredRaw, map[string]any{
		"title": "expired",
		"files": []map[string]any{{"path": "notes/c.txt", "operation": "create", "content": "x\n"}},
	})
	if expired.Code != http.StatusNotFound {
		t.Fatalf("expired status = %d", expired.Code)
	}
	liveRaw, live := mintGrant(t, fx, "Rotating", []string{"read"}, nil, false)
	nextRaw, nextHash, nextPrefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.RotateCapability(t.Context(), live.ID, nextHash, nextPrefix, time.Now()); err != nil {
		t.Fatal(err)
	}
	old := fx.send(fx.guest, http.MethodGet, "/api/v1/workspace", liveRaw, nil)
	neu := fx.send(fx.guest, http.MethodGet, "/api/v1/workspace", nextRaw, nil)
	if old.Code != http.StatusNotFound || neu.Code != http.StatusOK {
		t.Fatalf("rotation old = %d new = %d", old.Code, neu.Code)
	}
	if strings.Contains(neu.Body.String(), nextRaw) {
		t.Fatal("workspace response returned the raw token")
	}
}

func TestProposalGetDoesNotMutateAndLimitsHold(t *testing.T) {
	fx := newWorkspaceFixture(t, "propose")
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	created := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("README.md", base, "stable\n"))
	view := decodeProposal(t, created.Body.Bytes())
	before := readRepoFileHTTP(t, fx.root, "README.md")
	stored, err := fx.st.GetChangeset(t.Context(), view.ID, fx.ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/proposals", "/api/v1/proposals/" + view.ID, "/api/v1/proposals/" + view.ID + "/status"} {
		rec := fx.send(fx.guest, http.MethodGet, path, fx.token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d", path, rec.Code)
		}
	}
	getApply := fx.send(fx.guest, http.MethodGet, "/api/v1/proposals/"+view.ID+"/apply", fx.token, nil)
	if getApply.Code == http.StatusOK {
		t.Fatalf("GET apply status = %d", getApply.Code)
	}
	if string(readRepoFileHTTP(t, fx.root, "README.md")) != string(before) {
		t.Fatal("GET changed the workspace")
	}
	after, err := fx.st.GetChangeset(t.Context(), view.ID, fx.ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.PayloadSHA256 != stored.PayloadSHA256 || after.Status != stored.Status {
		t.Fatal("GET changed the stored proposal")
	}
	files := make([]map[string]any, 21)
	for i := range files {
		files[i] = map[string]any{"path": "notes/f" + string(rune('a'+i)) + ".txt", "operation": "create", "content": "x\n"}
	}
	tooMany := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", fx.token, map[string]any{"title": "too many", "files": files})
	if tooMany.Code != http.StatusUnprocessableEntity {
		t.Fatalf("file count status = %d body = %s", tooMany.Code, tooMany.Body.String())
	}
	cfg := config.Default()
	cfg.Demo = true
	cfg.Server.MaxRequestBytes = 128
	cfg.Storage.DataDir = fx.dataDir
	handler := NewGuestHandler(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), "test", Dependencies{
		Store:    fx.st,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
	huge := fx.send(handler, http.MethodPost, "/api/v1/proposals", fx.token, replaceProposal("README.md", base, strings.Repeat("x", 400)))
	if huge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d body = %s", huge.Code, huge.Body.String())
	}
}

func TestOperatorEndpointAndProposalReview(t *testing.T) {
	fx := newWorkspaceFixture(t, "read")
	if err := os.Remove(filepath.Join(fx.root, ".env")); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := dashboardSession(t, fx.operator)
	posted := postOperator(t, fx.operator, "/endpoints", cookie, mapForm(csrf, fx.ws.ID))
	if posted.Code != http.StatusSeeOther {
		t.Fatalf("create endpoint status = %d body = %s", posted.Code, posted.Body.String())
	}
	caps, err := fx.st.ListCapabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var endpoint store.Capability
	for _, cap := range caps {
		if cap.DisplayName == "ChatGPT" {
			endpoint = cap
		}
	}
	if endpoint.ID == "" || endpoint.Allows("apply") || !endpoint.Allows("read") || !endpoint.Allows("propose") {
		t.Fatalf("endpoint = %+v", endpoint)
	}
	page := getOperator(t, fx.operator, cookie)
	if strings.Contains(page, fx.token) {
		t.Fatal("dashboard showed a raw token")
	}
	if !strings.Contains(page, "ChatGPT") || !strings.Contains(page, "propose") {
		t.Fatalf("dashboard missing endpoint: %s", page)
	}
	base := hashBytes(t, readRepoFileHTTP(t, fx.root, "README.md"))
	raw := revealToken(t, posted)
	created := fx.send(fx.guest, http.MethodPost, "/api/v1/proposals", raw, replaceProposal("README.md", base, "reviewed\n"))
	if created.Code != http.StatusOK {
		t.Fatalf("endpoint proposal status = %d body = %s", created.Code, created.Body.String())
	}
	review := getOperator(t, fx.operator, cookie)
	if !strings.Contains(review, "Review me") || !strings.Contains(review, "ChatGPT") || !strings.Contains(review, ">Approve<") {
		t.Fatalf("proposal review missing from dashboard")
	}
}

type proposalFileView struct {
	Path       string `json:"path"`
	Operation  string `json:"operation"`
	BaseSHA256 string `json:"base_sha256"`
	Status     string `json:"status"`
}

type proposalResponse struct {
	ID                string             `json:"id"`
	Status            string             `json:"status"`
	EndpointID        string             `json:"endpoint_id"`
	BaseRevision      string             `json:"base_revision"`
	CurrentValidation string             `json:"current_validation"`
	Eligible          bool               `json:"eligible"`
	AwaitingApproval  bool               `json:"awaiting_approval"`
	Diff              string             `json:"diff"`
	Files             []proposalFileView `json:"files"`
}

func decodeProposal(t *testing.T, raw []byte) proposalResponse {
	t.Helper()
	var view proposalResponse
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("proposal json: %v body = %s", err, raw)
	}
	return view
}

func replaceProposal(path, base, content string) map[string]any {
	return map[string]any{
		"title": "Review me",
		"files": []map[string]any{{
			"path":        path,
			"operation":   "replace",
			"base_sha256": base,
			"content":     content,
		}},
	}
}

func mintGrant(t *testing.T, fx workspaceFixture, name string, perms, prefixes []string, inspectAll bool) (string, store.Capability) {
	t.Helper()
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	stored, scope, err := store.NormalizePermissions(perms)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := store.NormalizePrefixes(prefixes)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	cap, err := fx.st.CreateEndpoint(t.Context(), store.EndpointInput{
		WorkspaceID:  fx.ws.ID,
		Hash:         hash,
		Prefix:       prefix,
		DisplayName:  name,
		Permissions:  stored,
		Scope:        scope,
		PathPrefixes: paths,
		InspectAll:   inspectAll,
		Expires:      now.Add(time.Hour),
		Now:          now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw, cap
}

func changesetCount(t *testing.T, fx workspaceFixture) int {
	t.Helper()
	rows, err := fx.st.ListChangesets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

func mapForm(csrf, workspaceID string) map[string][]string {
	return map[string][]string{
		"csrf":         {csrf},
		"workspace_id": {workspaceID},
		"display_name": {"ChatGPT"},
		"description":  {"Remote chat"},
		"perm_read":    {"1"},
		"perm_propose": {"1"},
		"perm_inspect": {"1"},
		"ttl":          {"24h"},
	}
}

func revealToken(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if strings.Contains(cookie.Name, "reveal") || cookie.Name == "contextport_reveal" {
			_, token, ok := strings.Cut(cookie.Value, "|")
			if ok && token != "" {
				return token
			}
		}
	}
	t.Fatal("reveal cookie missing")
	return ""
}
