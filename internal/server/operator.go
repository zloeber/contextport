package server

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/demo"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/workspace"
)

type findingView struct {
	Severity string
	Path     string
	Rule     string
	Kind     string
}

type repoView struct {
	ID       string
	Label    string
	Branch   string
	Allow    string
	Deny     string
	Scanned  string
	Findings []findingView
	High     int
}

type pubView struct {
	ID      string
	Label   string
	Prefix  string
	Expires string
	Status  string
}

type auditView struct {
	When   string
	Action string
	Path   string
	Prefix string
	Remote string
}

type dashboardPage struct {
	Version       string
	CSRF          string
	Demo          bool
	GitHubStatus  string
	GitHubOK      bool
	LoopbackOpen  bool
	Error         string
	Notice        string
	RevealURL     string
	Repos         []repoView
	Pubs          []pubView
	Audit         []auditView
	DefaultDeny   string
	HasRepos      bool
	TunnelEnabled bool
	TunnelMode    string
	TunnelOrigin  string
	TunnelError   string
	TunnelRunning bool
}

type loginPage struct {
	Version string
	CSRF    string
	Error   string
}

func (h *handler) loginGet(w http.ResponseWriter, r *http.Request) {
	if h.openOperator() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	data, ok := h.issueSession(w, r, false)
	if !ok {
		http.Error(w, "session unavailable", http.StatusInternalServerError)
		return
	}
	h.render(w, "login", loginPage{Version: h.version, CSRF: data.CSRF})
}

func (h *handler) loginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	data, ok := h.currentSession(r)
	if !ok || !h.csrfOK(data, r.FormValue("csrf")) || !h.tokenOK(r.FormValue("password")) {
		fresh, issued := h.issueSession(w, r, false)
		if !issued {
			http.Error(w, "session unavailable", http.StatusInternalServerError)
			return
		}
		h.render(w, "login", loginPage{Version: h.version, CSRF: fresh.CSRF, Error: "Sign in failed."})
		return
	}
	if _, issued := h.issueSession(w, r, true); !issued {
		http.Error(w, "session unavailable", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	data, ok := h.currentSession(r)
	if !ok || !h.csrfOK(data, r.FormValue("csrf")) {
		http.Error(w, "form expired", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, h.sessionCookie(r, "", -1))
	if h.openOperator() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *handler) dashboard(w http.ResponseWriter, r *http.Request) {
	data, ok := h.ensureSession(w, r)
	if !h.requireOperator(w, r, data, ok) {
		return
	}
	if h.store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	flash := h.consumeFlash(w, r)
	page := dashboardPage{
		Version:      h.version,
		CSRF:         data.CSRF,
		Demo:         h.cfg.Demo,
		LoopbackOpen: h.openOperator(),
		DefaultDeny:  filter.DefaultDeny,
		RevealURL:    h.consumeReveal(w, r),
	}
	if flash.Level == "error" {
		page.Error = flash.Text
	} else {
		page.Notice = flash.Text
	}
	page.GitHubStatus, page.GitHubOK = h.localSourceStatus()
	if h.tunnel != nil && h.cfg.Tunnel.Mode != config.TunnelOff {
		st := h.tunnel.Status()
		page.TunnelEnabled = true
		page.TunnelMode = st.Mode
		page.TunnelOrigin = st.Origin
		page.TunnelError = st.Err
		page.TunnelRunning = st.Running
	}

	workspaces, err := h.store.ListWorkspaces(r.Context())
	if err != nil {
		http.Error(w, "could not load repositories", http.StatusInternalServerError)
		return
	}
	caps, err := h.store.ListCapabilities(r.Context())
	if err != nil {
		http.Error(w, "could not load publications", http.StatusInternalServerError)
		return
	}
	events, err := h.store.ListAudit(r.Context(), 8)
	if err != nil {
		http.Error(w, "could not load activity", http.StatusInternalServerError)
		return
	}
	now := time.Now()
	names := map[string]string{}
	for _, ws := range workspaces {
		page.Repos = append(page.Repos, toRepoView(r, ws))
		names[ws.ID] = ws.Name
	}
	for _, grant := range caps {
		page.Pubs = append(page.Pubs, toPubView(grant, names[grant.WorkspaceID], now))
	}
	for _, event := range events {
		page.Audit = append(page.Audit, auditView{
			When:   event.CreatedAt.Format("02 Jan 15:04 UTC"),
			Action: event.Action,
			Path:   event.Path,
			Prefix: event.TokenPrefix,
			Remote: event.RemoteAddr,
		})
	}
	page.HasRepos = len(page.Repos) > 0
	h.render(w, "dashboard", page)
}

func (h *handler) createRepo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	if !h.cfg.Demo {
		h.redirect(w, r, "error", "Point at a local directory.")
		return
	}
	dir, err := demo.Materialize(r.Context())
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if _, err := filter.NewPolicy(r.FormValue("allow"), r.FormValue("deny")); err != nil {
		_ = os.RemoveAll(dir)
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if _, err := h.store.CreateWorkspace(r.Context(), demo.Name, dir, h.cfg.HonorGitignore, h.cfg.MaxFileBytes, r.FormValue("allow"), r.FormValue("deny")); err != nil {
		_ = os.RemoveAll(dir)
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Added "+demo.Name+".")
}

func (h *handler) scanRepo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	ws, err := h.store.GetWorkspace(r.Context(), r.PathValue("id"))
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	high, err := highRiskVisible(ws.RootPath, ws.Allow, ws.Deny, h.cfg.ScanContent)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if high {
		h.redirect(w, r, "error", "Scan found high-risk files. Adjust the deny rules before creating a link.")
		return
	}
	h.redirect(w, r, "notice", "Scan finished with no high-risk files.")
}

func (h *handler) deleteRepo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	if err := h.store.DeleteWorkspace(r.Context(), r.PathValue("id")); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Repository removed.")
}

func (h *handler) createPublication(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	ttl, err := time.ParseDuration(r.FormValue("ttl"))
	if err != nil || !allowedTTL(ttl) {
		h.redirect(w, r, "error", "Choose a lifetime of 1 hour, 8 hours, 24 hours, or 7 days.")
		return
	}
	repoID := r.FormValue("repository_id")
	if !h.links.begin(repoID) {
		h.redirect(w, r, "error", linkBusyMessage)
		return
	}
	defer h.links.end(repoID)
	ws, err := h.store.GetWorkspace(r.Context(), repoID)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	high, err := highRiskVisible(ws.RootPath, ws.Allow, ws.Deny, h.cfg.ScanContent)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if high {
		h.redirect(w, r, "error", "Publication blocked. The scan found high-risk files in the visible tree.")
		return
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	now := time.Now()
	if _, err := h.store.CreateCapability(r.Context(), ws.ID, hash, prefix, "read", now.Add(ttl), now); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.setReveal(w, r, raw)
	h.redirect(w, r, "notice", "Link created. Copy it now. It will not be shown again.")
}

func (h *handler) revoke(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	if err := h.store.RevokeCapability(r.Context(), r.PathValue("id"), time.Now()); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Publication revoked.")
}

func (h *handler) tunnelStart(w http.ResponseWriter, r *http.Request) {
	if h.tunnel == nil {
		http.NotFound(w, r)
		return
	}
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	st := h.tunnel.Start(r.Context())
	if st.Err != "" {
		h.redirect(w, r, "error", st.Err)
		return
	}
	h.redirect(w, r, "notice", "Tunnel started.")
}

func (h *handler) changesetApprove(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	if h.store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := h.store.ApproveChangeset(r.Context(), r.PathValue("id"), time.Now()); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Change set approved.")
}

func (h *handler) tunnelStop(w http.ResponseWriter, r *http.Request) {
	if h.tunnel == nil {
		http.NotFound(w, r)
		return
	}
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	_ = h.tunnel.Stop()
	h.redirect(w, r, "notice", "Tunnel stopped.")
}

func (h *handler) guardPost(w http.ResponseWriter, r *http.Request) (data session.Data, ok bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return session.Data{}, false
	}
	data, ok = h.currentSession(r)
	if !h.requireOperator(w, r, data, ok) {
		return session.Data{}, false
	}
	if !h.csrfOK(data, r.FormValue("csrf")) {
		h.redirect(w, r, "error", "The form expired. Try again.")
		return session.Data{}, false
	}
	return data, true
}

func (h *handler) localSourceStatus() (string, bool) {
	if h.cfg.Demo {
		return "Demo handbook", true
	}
	return "Local workspace", true
}

func (h *handler) render(w http.ResponseWriter, name string, data any) {
	h.renderStatus(w, http.StatusOK, name, data)
}

func (h *handler) renderStatus(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := h.tmpl.ExecuteTemplate(w, name, data); err != nil {
		h.logger.Error("template render failed", "error", err, "template", name)
	}
}

func toRepoView(r *http.Request, ws store.Workspace) repoView {
	branch := ""
	if meta, err := workspace.Inspect(r.Context(), ws.RootPath); err == nil {
		branch = meta.Branch
	}
	return repoView{
		ID:     ws.ID,
		Label:  ws.Name,
		Branch: branch,
		Allow:  ws.Allow,
		Deny:   ws.Deny,
	}
}

func toPubView(grant store.Capability, label string, now time.Time) pubView {
	return pubView{
		ID:      grant.ID,
		Label:   label,
		Prefix:  grant.TokenPrefix,
		Expires: grant.ExpiresAt.Format("02 Jan 2006 15:04 UTC"),
		Status:  grant.Status(now),
	}
}

func allowedTTL(ttl time.Duration) bool {
	switch ttl {
	case time.Hour, 8 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour:
		return true
	default:
		return false
	}
}

func cleanError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, store.ErrConflict) {
		return "That repository and branch is already registered."
	}
	if errors.Is(err, store.ErrNotFound) {
		return "That record was not found."
	}
	text := err.Error()
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}
