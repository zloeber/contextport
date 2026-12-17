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
	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

func TestDashboardOffersDirectoryAndScope(t *testing.T) {
	handler := newTestHandler(t, config.Default())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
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

	approved := postOperator(t, handler, action, cookie, url.Values{"csrf": {csrfFrom(t, page)}})
	if approved.Code != http.StatusSeeOther {
		t.Fatalf("approve status = %d body = %s", approved.Code, approved.Body.String())
	}
	loaded, err = st.GetChangeset(t.Context(), cs.ID, rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ApprovedAt == nil {
		t.Fatal("approve did not set approved_at")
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
	req := httptest.NewRequest(http.MethodGet, "/", nil)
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
	req := httptest.NewRequest(http.MethodGet, "/", nil)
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
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
