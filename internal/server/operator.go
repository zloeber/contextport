package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	ID           string
	Label        string
	Directory    string
	Branch       string
	Allow        string
	Deny         string
	Scanned      string
	Findings     []findingView
	MoreFindings int
}

type pubView struct {
	ID          string
	Label       string
	Workspace   string
	Prefix      string
	Scope       string
	Permissions string
	Paths       string
	PathInput   string
	Expires     string
	Status      string
	LastUsed    string
	Description string
	CanRead     bool
	CanPropose  bool
	CanInspect  bool
	CanApply    bool
	InspectAll  bool
}

type changeFileView struct {
	Path      string
	Operation string
	Diff      string
}

type changeView struct {
	ID            string
	Label         string
	Title         string
	Endpoint      string
	Status        string
	NeedsApproval bool
	CanDiscard    bool
	Digest        string
	Files         []changeFileView
	Conflicts     []string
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
	RevealPrompt  string
	Repos         []repoView
	Pubs          []pubView
	Changes       []changeView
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
	}
	if scope, token := h.consumeReveal(w, r); token != "" {
		if scope == "propose" || scope == "apply" {
			page.RevealPrompt = writeCapabilityPrompt(scope, h.publicURL(r, token))
		} else {
			page.RevealURL = h.publicURL(r, token)
		}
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
		http.Error(w, "could not load workspaces", http.StatusInternalServerError)
		return
	}
	caps, err := h.store.ListCapabilities(r.Context())
	if err != nil {
		http.Error(w, "could not load publications", http.StatusInternalServerError)
		return
	}
	changes, err := h.store.ListChangesets(r.Context())
	if err != nil {
		http.Error(w, "could not load change sets", http.StatusInternalServerError)
		return
	}
	events, err := h.store.ListAudit(r.Context(), 8)
	if err != nil {
		http.Error(w, "could not load activity", http.StatusInternalServerError)
		return
	}
	now := time.Now()
	names := map[string]string{}
	capNames := map[string]string{}
	byID := map[string]store.Workspace{}
	for _, ws := range workspaces {
		view := toRepoView(r, ws)
		if report, ok := h.lookupScan(ws.ID); ok {
			view.Findings = report.findings
			view.MoreFindings = report.more
			view.Scanned = report.at.Format("02 Jan 15:04")
		}
		page.Repos = append(page.Repos, view)
		names[ws.ID] = ws.Name
		byID[ws.ID] = ws
	}
	for _, grant := range caps {
		endpoint := grant.DisplayName
		if endpoint == "" {
			endpoint = grant.TokenPrefix
		}
		capNames[grant.ID] = endpoint
		if grant.Status(now) == "revoked" {
			continue
		}
		page.Pubs = append(page.Pubs, toPubView(grant, names[grant.WorkspaceID], now))
	}
	for _, cs := range changes {
		label, ok := names[cs.WorkspaceID]
		if !ok {
			continue
		}
		view := changeView{
			ID:         cs.ID,
			Label:      label,
			Title:      cs.Title,
			Endpoint:   capNames[cs.CapabilityID],
			Status:     cs.Status,
			CanDiscard: cs.AppliedAt == nil && cs.Status != "applied",
		}
		if cs.Kind == "proposal" && cs.Sealed {
			if overlaps, err := h.store.ListOverlaps(r.Context(), cs.WorkspaceID, cs.ID); err == nil {
				for _, item := range overlaps {
					view.Conflicts = append(view.Conflicts, item.Path+" · "+item.ProposalID)
				}
			}
		}
		if cs.ApprovedAt == nil && cs.AppliedAt == nil && cs.Status != "applied" {
			if ws, ok := byID[cs.WorkspaceID]; ok {
				files, digest, ok := h.changeFiles(r, ws, cs.ID)
				if ok {
					view.Files = files
					view.Digest = digest
					view.NeedsApproval = true
				}
			}
		}
		page.Changes = append(page.Changes, view)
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

func (h *handler) createWorkspace(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	allow := r.FormValue("allow")
	deny := r.FormValue("deny")
	if _, err := filter.NewPolicy(allow, deny); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	root, name, removeOnErr, err := h.chooseWorkspaceRoot(r)
	if err != nil {
		h.redirect(w, r, "error", workspaceRootMessage(err))
		return
	}
	ws, created, err := reuseOrCreateWorkspace(r.Context(), h.store, name, root, h.cfg.HonorGitignore, h.cfg.MaxFileBytes, allow, deny)
	if err != nil {
		if removeOnErr {
			_ = os.RemoveAll(root)
		}
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if created {
		h.redirect(w, r, "notice", "Added "+ws.Name+".")
		return
	}
	h.redirect(w, r, "notice", "That directory is already registered.")
}

// chooseWorkspaceRoot resolves the operator's directory. An empty value in demo
// mode materializes the handbook. The returned error text does not include the path.
func (h *handler) chooseWorkspaceRoot(r *http.Request) (root, name string, removeOnErr bool, err error) {
	raw := strings.TrimSpace(r.FormValue("directory"))
	if raw == "" {
		if !h.cfg.Demo {
			return "", "", false, errDirectoryRequired
		}
		dir, matErr := demo.Materialize(r.Context())
		if matErr != nil {
			return "", "", false, matErr
		}
		if err := workspace.DataOutside(dir, h.cfg.Storage.DataDir, h.cfg.Storage.DatabasePath); err != nil {
			_ = os.RemoveAll(dir)
			return "", "", false, err
		}
		return dir, demo.Name, true, nil
	}
	cleaned := filepath.Clean(raw)
	abs, absErr := filepath.Abs(cleaned)
	if absErr != nil || cleaned == "" {
		return "", "", false, errDirectoryRequired
	}
	info, statErr := os.Stat(abs)
	if statErr != nil || !info.IsDir() {
		return "", "", false, errNotDirectory
	}
	if _, inspectErr := workspace.Inspect(r.Context(), abs); inspectErr != nil {
		return "", "", false, errNotWorkTree
	}
	if err := workspace.DataOutside(abs, h.cfg.Storage.DataDir, h.cfg.Storage.DatabasePath); err != nil {
		return "", "", false, err
	}
	return abs, filepath.Base(abs), false, nil
}

var (
	errDirectoryRequired = errors.New("choose a directory on this machine")
	errNotDirectory      = errors.New("that path is not a directory")
	errNotWorkTree       = errors.New("that directory is not a git working tree")
)

func workspaceRootMessage(err error) string {
	switch {
	case errors.Is(err, errDirectoryRequired):
		return "Choose a directory on this machine."
	case errors.Is(err, errNotDirectory):
		return "That path is not a directory."
	case errors.Is(err, errNotWorkTree):
		return "That directory is not a git working tree."
	case errors.Is(err, workspace.ErrDataInside):
		return workspace.ErrDataInside.Error()
	default:
		return cleanError(err)
	}
}

// reuseOrCreateWorkspace returns the existing row when root_path matches.
// A second submit of the same directory does not insert another row.
func reuseOrCreateWorkspace(ctx context.Context, st *store.Store, name, root string, honorGitignore bool, maxFileBytes int64, allow, deny string) (store.Workspace, bool, error) {
	existing, err := st.FindWorkspaceByRoot(ctx, root)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.Workspace{}, false, err
	}
	ws, err := st.CreateWorkspace(ctx, name, root, honorGitignore, maxFileBytes, allow, deny)
	if err != nil {
		return store.Workspace{}, false, err
	}
	return ws, true, nil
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
	result, err := scanVisible(ws.RootPath, ws.Allow, ws.Deny, h.cfg.ScanContent)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	views := highRiskViews(result.Findings)
	if len(views) > 0 {
		h.rememberScan(ws.ID, views)
		h.redirect(w, r, "error", riskFlash("Scan found high-risk files", views, result.ContentCut)+". Adjust the deny rules before creating a link.")
		return
	}
	h.forgetScan(ws.ID)
	h.redirect(w, r, "notice", "Scan finished with no high-risk files.")
}

func (h *handler) deleteRepo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	if err := h.store.DeleteWorkspace(r.Context(), id); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.forgetScan(id)
	h.redirect(w, r, "notice", "Workspace removed.")
}

func (h *handler) createPublication(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	scope := strings.TrimSpace(r.FormValue("scope"))
	if scope == "" {
		scope = "read"
	}
	if !capabilityScope(scope) {
		h.redirect(w, r, "error", "Choose a scope of read, propose, or apply.")
		return
	}
	rawTTL := strings.TrimSpace(r.FormValue("ttl"))
	if scope == "apply" && rawTTL == "" {
		rawTTL = "1h"
	}
	ttl, err := time.ParseDuration(rawTTL)
	if scope == "apply" {
		if err != nil || !allowedApplyTTL(ttl) {
			h.redirect(w, r, "error", "An apply link lasts 1 hour, 8 hours, or 24 hours.")
			return
		}
	} else if err != nil || !allowedTTL(ttl) {
		h.redirect(w, r, "error", "Choose a lifetime of 1 hour, 8 hours, 24 hours, or 7 days.")
		return
	}
	repoID := r.FormValue("workspace_id")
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
	result, err := scanVisible(ws.RootPath, ws.Allow, ws.Deny, h.cfg.ScanContent)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	views := highRiskViews(result.Findings)
	if len(views) > 0 {
		h.rememberScan(ws.ID, views)
		h.redirect(w, r, "error", riskFlash("Publication blocked. The scan found high-risk files", views, result.ContentCut))
		return
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	now := time.Now()
	if _, err := h.store.CreateCapability(r.Context(), ws.ID, hash, prefix, scope, now.Add(ttl), now); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.setReveal(w, r, scope, raw)
	if scope == "read" {
		h.redirect(w, r, "notice", "Link created. Copy it now. It will not be shown again.")
		return
	}
	h.redirect(w, r, "notice", "Credential created. Copy it now. It will not be shown again.")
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
	cs, err := h.store.ApproveChangeset(r.Context(), r.PathValue("id"), r.FormValue("digest"), time.Now())
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.recordAudit(r, cs.WorkspaceID, cs.CapabilityID, "approve", "")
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

func (h *handler) changeFiles(r *http.Request, ws store.Workspace, id string) ([]changeFileView, string, bool) {
	records, err := h.store.ListChangesetFiles(r.Context(), id)
	if err != nil || len(records) == 0 {
		return nil, "", false
	}
	preview, err := h.stager().ApprovalPreview(r.Context(), ws, id)
	if err != nil || len(preview) == 0 {
		return nil, "", false
	}
	byPath := make(map[string]store.ChangesetFile, len(records))
	for _, record := range records {
		byPath[record.Path] = record
	}
	out := make([]changeFileView, 0, len(preview))
	shown := make([]store.ChangesetFile, 0, len(preview))
	for _, file := range preview {
		if filepath.IsAbs(file.Path) {
			continue
		}
		record, ok := byPath[file.Path]
		if !ok {
			continue
		}
		out = append(out, changeFileView{Path: file.Path, Operation: file.Operation, Diff: file.Diff})
		shown = append(shown, record)
	}
	if len(out) == 0 || len(shown) != len(records) {
		return nil, "", false
	}
	return out, store.DigestFiles(shown), true
}

func toRepoView(r *http.Request, ws store.Workspace) repoView {
	branch := ""
	if meta, err := workspace.Inspect(r.Context(), ws.RootPath); err == nil {
		branch = meta.Branch
	}
	return repoView{
		ID:        ws.ID,
		Label:     ws.Name,
		Directory: ws.RootPath,
		Branch:    branch,
		Allow:     ws.Allow,
		Deny:      ws.Deny,
	}
}

func toPubView(grant store.Capability, label string, now time.Time) pubView {
	name := grant.DisplayName
	if name == "" {
		name = label
	}
	last := "never"
	if grant.LastUsedAt != nil {
		last = grant.LastUsedAt.Format("02 Jan 15:04 UTC")
	}
	paths := grant.PathPrefixes
	if paths == "" {
		paths = "entire permitted workspace"
	}
	return pubView{
		ID:          grant.ID,
		Label:       name,
		Workspace:   label,
		Prefix:      grant.TokenPrefix,
		Scope:       grant.Scope,
		Permissions: strings.Join(grant.PermissionList(), ", "),
		Paths:       paths,
		PathInput:   grant.PathPrefixes,
		Expires:     grant.ExpiresAt.Format("02 Jan 2006 15:04 UTC"),
		Status:      grant.Status(now),
		LastUsed:    last,
		Description: grant.Description,
		CanRead:     grant.Allows("read"),
		CanPropose:  grant.Allows("propose"),
		CanInspect:  grant.Allows("inspect_proposals"),
		CanApply:    grant.Allows("apply"),
		InspectAll:  grant.InspectAll,
	}
}

func writeCapabilityPrompt(scope, pageURL string) string {
	var b strings.Builder
	b.WriteString("Open this URL with web browsing only. There is no ContextPort tool in this chat. Do not use code execution and do not call /api/.\n\n")
	b.WriteString("This is a " + scope + " capability. You may read the files linked on the page and you may change files by replying with the CONTEXTPORT-FILE blocks the page shows. You cannot create the change set yourself.\n\n")
	if scope == "apply" {
		b.WriteString("The operator pastes your reply into ContextPort. Apply does not wait for dashboard approval.\n\n")
	} else {
		b.WriteString("The operator pastes your reply into ContextPort. Apply stays forbidden until they approve that change set on the local dashboard.\n\n")
	}
	b.WriteString(pageURL)
	if !strings.HasSuffix(pageURL, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

func capabilityScope(scope string) bool {
	switch scope {
	case "read", "propose", "apply":
		return true
	default:
		return false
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

func allowedApplyTTL(ttl time.Duration) bool {
	switch ttl {
	case time.Hour, 8 * time.Hour, 24 * time.Hour:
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
		return "That record already exists."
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
