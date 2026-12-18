package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestDashboardOffersDirectoryAndScope(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	req := newOperatorRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="directory"`) {
		t.Fatalf("directory input missing: %s", body)
	}
	if !strings.Contains(body, `name="scope"`) || !strings.Contains(body, `value="read" selected`) {
		t.Fatalf("scope select missing read default: %s", body)
	}
	if strings.Contains(body, `name="repository"`) || strings.Contains(body, `name="branch"`) {
		t.Fatalf("old repository form is still present: %s", body)
	}
}

func TestRegisterLocalDirectoryReusesRow(t *testing.T) {
	var log bytes.Buffer
	cfg := config.Default()
	cfg.Demo = false
	st, handler := openDashboard(t, cfg, &log)
	dir := initWorkspaceRepo(t)
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		t.Fatal(err)
	}
	cookie, csrf := dashboardSession(t, handler)

	first := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if first.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d body = %s", first.Code, first.Body.String())
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	if rows[0].RootPath != abs {
		t.Fatalf("root_path = %s", rows[0].RootPath)
	}
	id := rows[0].ID

	again := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir + "/."},
		"deny":      {filter.DefaultDeny},
	})
	if again.Code != http.StatusSeeOther {
		t.Fatalf("second register status = %d", again.Code)
	}
	rows, err = st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("second submit workspaces = %+v", rows)
	}

	file := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {filepath.Join(dir, "README.md")},
	})
	if file.Code != http.StatusSeeOther {
		t.Fatalf("file status = %d", file.Code)
	}
	plain := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {t.TempDir()},
	})
	if plain.Code != http.StatusSeeOther {
		t.Fatalf("plain directory status = %d", plain.Code)
	}
	rows, err = st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("rejected paths created workspaces: %+v", rows)
	}
	logged := log.String()
	if strings.Contains(logged, abs) || strings.Contains(logged, csrf) {
		t.Fatal("access log contains the directory or the csrf token")
	}
}

func TestScanNamesHighRiskPaths(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	writeWorkspaceFile(t, filepath.Join(dir, "notes", "token.txt"), "ghp_exampleexampleexample\n")
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {""},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	scanned := postOperator(t, handler, "/repos/"+rows[0].ID+"/scan", cookie, url.Values{
		"csrf": {csrf},
	})
	page := dashboardAfter(t, handler, cookie, scanned)
	if !strings.Contains(page, "High-risk paths") || !strings.Contains(page, ".env") || !strings.Contains(page, "notes/token.txt") {
		t.Fatalf("scan summary = %s", page)
	}
	if !strings.Contains(page, "Scan found high-risk files") {
		t.Fatalf("banner omitted the path summary: %s", page)
	}
	if strings.Contains(page, "SECRET=1") || strings.Contains(page, "ghp_exampleexampleexample") {
		t.Fatal("scan summary included file contents")
	}
}

func TestRegisterWorkspaceRequiresCSRF(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, _ := dashboardSession(t, handler)

	missing := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"directory": {dir},
	})
	if missing.Code != http.StatusSeeOther {
		t.Fatalf("missing csrf status = %d", missing.Code)
	}
	wrong := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {"nope"},
		"directory": {dir},
	})
	if wrong.Code != http.StatusSeeOther {
		t.Fatalf("wrong csrf status = %d", wrong.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("csrf failure created %d workspaces", len(rows))
	}
}

func TestDashboardApproveSetsApprovedAt(t *testing.T) {
	var log bytes.Buffer
	cfg := config.Default()
	cfg.Demo = false
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	st, handler := openDashboard(t, cfg, &log)
	dir := initWorkspaceRepo(t)
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	grant, err := st.CreateCapability(t.Context(), rows[0].ID, hash, prefix, "propose", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := st.CreateChangeset(t.Context(), rows[0].ID, grant.ID, now.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	stager := &changeset.Stager{Store: st, DataDir: cfg.Storage.DataDir}
	readme := readRepoFileHTTP(t, dir, "README.md")
	if err := stager.Stage(t.Context(), rows[0], cs.ID, changeset.File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: hashBytes(t, readme),
		Content:    []byte("goodbye\n"),
	}); err != nil {
		t.Fatalf("stage: %v", err)
	}

	page := getOperator(t, handler, cookie)
	action := `/changesets/` + cs.ID + `/approve`
	if !strings.Contains(page, `action="`+action+`"`) || !strings.Contains(page, ">Approve<") {
		t.Fatalf("approve button missing: %s", page)
	}
	denied := postOperator(t, handler, action, cookie, url.Values{"csrf": {"nope"}})
	if denied.Code != http.StatusSeeOther {
		t.Fatalf("wrong csrf approve status = %d", denied.Code)
	}
	loaded, err := st.GetChangeset(t.Context(), cs.ID, rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ApprovedAt != nil {
		t.Fatal("wrong csrf set approved_at")
	}

	approved := postOperator(t, handler, action, cookie, url.Values{
		"csrf":   {csrfFrom(t, page)},
		"digest": {digestFrom(t, page)},
	})
	if approved.Code != http.StatusSeeOther {
		t.Fatalf("approve status = %d body = %s", approved.Code, approved.Body.String())
	}
	loaded, err = st.GetChangeset(t.Context(), cs.ID, rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ApprovedAt == nil || loaded.ApprovalDigest == "" {
		t.Fatalf("approve did not set approved_at or the digest: %+v", loaded)
	}
	events, err := st.ListAudit(t.Context(), 8)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) != 1 || events[0].Action != "approve" || events[0].WorkspaceID != rows[0].ID || events[0].PublicationID != grant.ID {
		t.Fatalf("audit = %+v", events)
	}
	if strings.Contains(events[0].Path, dir) || strings.Contains(events[0].Path, raw) || strings.Contains(events[0].RemoteAddr, raw) {
		t.Fatalf("audit stored the directory or the token: %+v", events[0])
	}
	after := getOperator(t, handler, cookie)
	if strings.Contains(after, `action="`+action+`"`) {
		t.Fatalf("approved change set still has an approve button: %s", after)
	}
	logged := log.String()
	if strings.Contains(logged, dir) || strings.Contains(logged, raw) || strings.Contains(logged, csrf) {
		t.Fatal("access log contains the directory, token, or csrf token")
	}
}

func TestApplyScopeRejectsTTLAbove24Hours(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	st, handler := openDashboard(t, cfg, io.Discard)
	t.Cleanup(func() {
		rows, err := st.ListWorkspaces(context.Background())
		if err != nil {
			return
		}
		for _, ws := range rows {
			if strings.Contains(ws.RootPath, "contextport-handbook-") {
				_ = os.RemoveAll(ws.RootPath)
			}
		}
	})
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf": {csrf},
		"deny": {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("demo register status = %d body = %s", registered.Code, registered.Body.String())
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "contextport/handbook" {
		t.Fatalf("demo workspace = %+v", rows)
	}

	rejected := postOperator(t, handler, "/publications", cookie, url.Values{
		"csrf":         {csrf},
		"workspace_id": {rows[0].ID},
		"scope":        {"apply"},
		"ttl":          {"168h"},
	})
	if rejected.Code != http.StatusSeeOther {
		t.Fatalf("apply 7d status = %d", rejected.Code)
	}
	caps, err := st.ListCapabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(caps) != 0 {
		t.Fatalf("apply above 24h minted %d capabilities", len(caps))
	}

	started := time.Now()
	minted := postOperator(t, handler, "/publications", cookie, url.Values{
		"csrf":         {csrf},
		"workspace_id": {rows[0].ID},
		"scope":        {"apply"},
	})
	if minted.Code != http.StatusSeeOther {
		t.Fatalf("apply default status = %d body = %s", minted.Code, minted.Body.String())
	}
	caps, err = st.ListCapabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(caps) != 1 || caps[0].Scope != "apply" {
		t.Fatalf("apply default capabilities = %+v", caps)
	}
	if caps[0].ExpiresAt.Before(started.Add(time.Hour-time.Minute)) || caps[0].ExpiresAt.After(time.Now().Add(time.Hour+time.Minute)) {
		t.Fatalf("apply default expiry = %s", caps[0].ExpiresAt)
	}

	week := postOperator(t, handler, "/publications", cookie, url.Values{
		"csrf":         {csrf},
		"workspace_id": {rows[0].ID},
		"scope":        {"read"},
		"ttl":          {"168h"},
	})
	if week.Code != http.StatusSeeOther {
		t.Fatalf("read 7d status = %d body = %s", week.Code, week.Body.String())
	}
	caps, err = st.ListCapabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(caps) != 2 {
		t.Fatalf("capabilities after read 7d = %d", len(caps))
	}
	var sawRead bool
	for _, grant := range caps {
		if grant.Scope == "read" {
			sawRead = true
		}
	}
	if !sawRead {
		t.Fatal("read scope did not keep the 7 day lifetime")
	}
}

func TestDashboardApproveShowsDiff(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatalf("list workspaces: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	now := time.Now().UTC()
	_, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	grant, err := st.CreateCapability(t.Context(), rows[0].ID, hash, prefix, "propose", now.Add(time.Hour), now)
	if err != nil {
		t.Fatalf("capability: %v", err)
	}
	cs, err := st.CreateChangeset(t.Context(), rows[0].ID, grant.ID, now.Add(24*time.Hour), now)
	if err != nil {
		t.Fatalf("changeset: %v", err)
	}
	stager := &changeset.Stager{Store: st, DataDir: cfg.Storage.DataDir}
	readme := readRepoFileHTTP(t, dir, "README.md")
	if err := stager.Stage(t.Context(), rows[0], cs.ID, changeset.File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: hashBytes(t, readme),
		Content:    []byte("goodbye\n"),
	}); err != nil {
		t.Fatalf("stage readme: %v", err)
	}
	secret := []byte("secret-hidden\n")
	if err := os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("present\n"), 0o644); err != nil {
		t.Fatalf("write ignored: %v", err)
	}
	if err := st.UpsertChangesetFile(t.Context(), cs.ID, "ignored.txt", "replace", hashBytes(t, []byte("present\n")), hashBytes(t, secret), int64(len(secret))); err != nil {
		t.Fatalf("upsert ignored: %v", err)
	}
	staged := filepath.Join(cfg.Storage.DataDir, "staging", cs.ID, "ignored.txt")
	if err := os.MkdirAll(filepath.Dir(staged), 0o700); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	if err := os.WriteFile(staged, secret, 0o600); err != nil {
		t.Fatalf("write staged secret: %v", err)
	}
	page := getOperator(t, handler, cookie)
	if !strings.Contains(page, "README.md") || !strings.Contains(page, "replace") || !strings.Contains(page, "goodbye") {
		t.Fatalf("approve page missing the diff: %s", page)
	}
	if !strings.Contains(page, `action="/changesets/`+cs.ID+`/approve"`) {
		t.Fatalf("approve button missing: %s", page)
	}
	if strings.Contains(page, "secret-hidden") {
		t.Fatalf("hidden diff was shown: %s", page)
	}
}

func TestApproveRejectsDigestFromBeforeRestage(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatalf("list workspaces: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	now := time.Now().UTC()
	_, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	grant, err := st.CreateCapability(t.Context(), rows[0].ID, hash, prefix, "propose", now.Add(time.Hour), now)
	if err != nil {
		t.Fatalf("capability: %v", err)
	}
	cs, err := st.CreateChangeset(t.Context(), rows[0].ID, grant.ID, now.Add(24*time.Hour), now)
	if err != nil {
		t.Fatalf("changeset: %v", err)
	}
	original := readRepoFileHTTP(t, dir, "README.md")
	stager := &changeset.Stager{Store: st, DataDir: cfg.Storage.DataDir}
	if err := stager.Stage(t.Context(), rows[0], cs.ID, changeset.File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: hashBytes(t, original),
		Content:    []byte("goodbye\n"),
	}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	page := getOperator(t, handler, cookie)
	oldDigest := digestFrom(t, page)
	if !strings.Contains(page, ">Approve<") {
		t.Fatalf("approve button missing: %s", page)
	}
	if err := stager.Stage(t.Context(), rows[0], cs.ID, changeset.File{
		Path:       "README.md",
		Operation:  "replace",
		BaseSHA256: hashBytes(t, original),
		Content:    []byte("smuggled\n"),
	}); err != nil {
		t.Fatalf("restage: %v", err)
	}
	posted := postOperator(t, handler, "/changesets/"+cs.ID+"/approve", cookie, url.Values{
		"csrf":   {csrfFrom(t, page)},
		"digest": {oldDigest},
	})
	if posted.Code != http.StatusSeeOther {
		t.Fatalf("approve status = %d", posted.Code)
	}
	loaded, err := st.GetChangeset(t.Context(), cs.ID, rows[0].ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.ApprovedAt != nil {
		t.Fatalf("stale digest set approved_at: %+v", loaded)
	}
	if string(readRepoFileHTTP(t, dir, "README.md")) != string(original) {
		t.Fatalf("tree changed to %q", readRepoFileHTTP(t, dir, "README.md"))
	}
}

func TestWriteScopeRevealOmitsGuestURL(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	_, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, _ := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrfFrom(t, getOperator(t, handler, cookie))},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	page := getOperator(t, handler, cookie)
	id := workspaceID(t, page)
	for _, scope := range []string{"propose", "apply"} {
		posted := postOperator(t, handler, "/publications", cookie, url.Values{
			"csrf":         {csrfFrom(t, page)},
			"workspace_id": {id},
			"scope":        {scope},
			"ttl":          {"1h"},
		})
		if posted.Code != http.StatusSeeOther {
			t.Fatalf("%s status = %d", scope, posted.Code)
		}
		body := dashboardAfter(t, handler, cookie, posted)
		if !strings.Contains(body, "/s/") || strings.Contains(body, "Authorization: Bearer ") {
			t.Fatalf("%s reveal = %s", scope, body)
		}
		if !strings.Contains(body, "you may change files") || !strings.Contains(body, "no ContextPort tool") || !strings.Contains(body, "Copy for chat") {
			t.Fatalf("%s prompt missing change instructions: %s", scope, body)
		}
		if scope == "propose" && !strings.Contains(body, "approve that change set on the local dashboard") {
			t.Fatalf("propose prompt = %s", body)
		}
		if scope == "apply" && !strings.Contains(body, "does not wait for dashboard approval") {
			t.Fatalf("apply prompt = %s", body)
		}
		page = body
	}
	posted := postOperator(t, handler, "/publications", cookie, url.Values{
		"csrf":         {csrfFrom(t, page)},
		"workspace_id": {id},
		"scope":        {"read"},
		"ttl":          {"1h"},
	})
	body := dashboardAfter(t, handler, cookie, posted)
	if !strings.Contains(body, "/s/") {
		t.Fatalf("read reveal missing /s/ url: %s", body)
	}
}

func TestStageChatProposal(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	cfg.Storage.DataDir = t.TempDir()
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	now := time.Now().UTC()
	_, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCapability(t.Context(), rows[0].ID, hash, prefix, "propose", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	sum := hashBytes(t, []byte("hello\n"))
	proposal := "CONTEXTPORT-FILE README.md sha256:" + sum + "\nhello world\nCONTEXTPORT-END\n"
	posted := postOperator(t, handler, "/proposals", cookie, url.Values{
		"csrf":         {csrf},
		"workspace_id": {rows[0].ID},
		"proposal":     {proposal},
	})
	page := dashboardAfter(t, handler, cookie, posted)
	if !strings.Contains(page, "Staged the chat reply") {
		t.Fatalf("stage page = %s", page)
	}
	changes, err := st.ListChangesets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].WorkspaceID != rows[0].ID {
		t.Fatalf("changesets = %+v", changes)
	}
	files, err := st.ListChangesetFiles(t.Context(), changes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "README.md" || files[0].Operation != "replace" {
		t.Fatalf("files = %+v", files)
	}
	if string(readRepoFileHTTP(t, dir, "README.md")) != "hello\n" {
		t.Fatal("staging wrote the workspace")
	}
}

func TestRevokedPublicationIsHidden(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = false
	st, handler := openDashboard(t, cfg, io.Discard)
	dir := initWorkspaceRepo(t)
	cookie, csrf := dashboardSession(t, handler)
	registered := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
		"deny":      {filter.DefaultDeny},
	})
	if registered.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", registered.Code)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("workspaces = %d", len(rows))
	}
	now := time.Now().UTC()
	_, hash, prefix, err := capability.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	grant, err := st.CreateCapability(t.Context(), rows[0].ID, hash, prefix, "read", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	shown := getOperator(t, handler, cookie)
	if !strings.Contains(shown, prefix) {
		t.Fatalf("active publication missing: %s", shown)
	}
	if err := st.RevokeCapability(t.Context(), grant.ID, now); err != nil {
		t.Fatal(err)
	}
	hidden := getOperator(t, handler, cookie)
	if strings.Contains(hidden, prefix) {
		t.Fatalf("revoked publication still shown: %s", hidden)
	}
}

func TestDashboardRejectsDataDirInsideWorkspace(t *testing.T) {
	dir := initWorkspaceRepo(t)
	cfg := config.Default()
	cfg.Demo = false
	cfg.Storage.DataDir = filepath.Join(dir, "nested-data")
	cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	st, handler := openDashboard(t, cfg, io.Discard)
	cookie, csrf := dashboardSession(t, handler)
	posted := postOperator(t, handler, "/workspaces", cookie, url.Values{
		"csrf":      {csrf},
		"directory": {dir},
	})
	if posted.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d", posted.Code)
	}
	body := dashboardAfter(t, handler, cookie, posted)
	if !strings.Contains(body, "data directory must be outside the workspace") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, dir) || strings.Contains(body, cfg.Storage.DataDir) || strings.Contains(body, cfg.Storage.DatabasePath) {
		t.Fatalf("error contains a path: %s", body)
	}
	rows, err := st.ListWorkspaces(t.Context())
	if err != nil {
		t.Fatalf("list workspaces: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("workspaces = %+v", rows)
	}
}

func digestFrom(t *testing.T, body string) string {
	t.Helper()
	const key = `name="digest" value="`
	i := strings.Index(body, key)
	if i < 0 {
		t.Fatalf("digest not found in %s", body)
	}
	rest := body[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		t.Fatalf("digest value not terminated")
	}
	return rest[:j]
}

func dashboardAfter(t *testing.T, handler http.Handler, session *http.Cookie, rec *httptest.ResponseRecorder) string {
	t.Helper()
	req := newOperatorRequest(http.MethodGet, "/", nil)
	if session != nil {
		req.AddCookie(session)
	}
	for _, cookie := range rec.Result().Cookies() {
		req.AddCookie(cookie)
	}
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	if out.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d", out.Code)
	}
	return out.Body.String()
}

func openDashboard(t *testing.T, cfg config.Config, log io.Writer) (*store.Store, http.Handler) {
	t.Helper()
	if log == nil {
		log = io.Discard
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	handler := NewHandler(cfg, slog.New(slog.NewJSONHandler(log, nil)), "test", Dependencies{
		Store:    st,
		Sessions: session.New([]byte("0123456789abcdef0123456789abcdef")),
	})
	return st, handler
}

func dashboardSession(t *testing.T, handler http.Handler) (*http.Cookie, string) {
	t.Helper()
	req := newOperatorRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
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

func getOperator(t *testing.T, handler http.Handler, cookie *http.Cookie) string {
	t.Helper()
	req := newOperatorRequest(http.MethodGet, "/", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	return rec.Body.String()
}

func postOperator(t *testing.T, handler http.Handler, path string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := newOperatorRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
