package server

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/workspace"
)

type guestPage struct {
	Repo    string
	Branch  string
	Expires string
	API     string
}

type treeItem struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

type blobResponse struct {
	Path     string `json:"path"`
	Size     int    `json:"size"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"too_large"`
	Content  string `json:"content,omitempty"`
}

func (h *handler) guestRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/s/"+r.PathValue("token")+"/", http.StatusSeeOther)
}

type guideLink struct {
	Path string
	Href string
}

type guidePage struct {
	Repo       string
	Branch     string
	Expires    string
	Intro      string
	TreeURL    string
	BlobURL    string
	BrowseURL  string
	CanChange  bool
	Scope      string
	ChangeNote string
	Files      []guideLink
	FilesCut   bool
	Start      []string
	StartHrefs []string
	Map        []guideRow
	MapRest    bool
	MapEmpty   bool
	TreeError  bool
}

func (h *handler) guestGuide(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuestScope(w, r, "read", "propose", "apply")
	if !ok {
		return
	}
	token := r.PathValue("token")
	origin := requestOrigin(r)
	base := origin + "/s/" + token
	expires := grant.ExpiresAt.Format("02 Jan 2006 15:04 UTC")
	branch := workspaceBranch(r, ws)
	page := guidePage{
		Repo:      ws.Name,
		Branch:    branch,
		Expires:   expires,
		Intro:     "This is a filtered, read-only view of " + ws.Name + " on " + branch + " until " + expires + ". The secret is this URL. A 404 means the link is expired, revoked, or the path was filtered. Do not ask for a GitHub token.",
		TreeURL:   base + "/api/tree",
		BlobURL:   base + "/api/blob",
		BrowseURL: base + "/browse",
	}
	if grant.Scope == "propose" || grant.Scope == "apply" {
		page.CanChange = true
		page.Scope = grant.Scope
		page.Intro = "This is a filtered view of " + ws.Name + " on " + branch + " until " + expires + ". You may read the files linked on this page and you may change files. Open those links with the same web browsing tool that opened this page. Do not use code execution. Do not request any /api/ URL. This chat cannot send POST or PUT."
		if grant.Scope == "apply" {
			page.ChangeNote = "The operator pastes your reply into ContextPort. After that, apply does not wait for dashboard approval."
		} else {
			page.ChangeNote = "The operator pastes your reply into ContextPort. Apply stays forbidden until they approve that change set on the local dashboard."
		}
	}
	reader, err := openWorkspaceReader(ws)
	if err != nil {
		page.TreeError = true
		h.renderStatus(w, http.StatusBadGateway, "guide", page)
		return
	}
	entries, err := reader.Tree(r.Context())
	if err != nil {
		page.TreeError = true
		h.renderStatus(w, http.StatusBadGateway, "guide", page)
		return
	}
	guideEntries := guideEntriesFrom(entries)
	paths := orientationPaths(guideEntries)
	page.Start = paths
	page.StartHrefs = make([]string, len(paths))
	for i, item := range paths {
		page.StartHrefs[i] = page.BlobURL + "?path=" + url.QueryEscape(item)
	}
	if page.CanChange {
		page.Files, page.FilesCut = guideFileLinks(base, guideEntries)
		for i, item := range paths {
			page.StartHrefs[i] = base + "/file?path=" + url.QueryEscape(item)
		}
	}
	page.Map, page.MapRest = guideMap(guideEntries)
	page.MapEmpty = len(guideEntries) == 0
	_ = h.store.AddAudit(r.Context(), ws.ID, grant.ID, "guide", "", r.RemoteAddr, time.Now())
	h.render(w, "guide", page)
}

const maxGuideFiles = 400

func guideFileLinks(base string, entries []guideEntry) ([]guideLink, bool) {
	var paths []string
	for _, entry := range entries {
		if entry.Type == "blob" && entry.Path != "" {
			paths = append(paths, entry.Path)
		}
	}
	sort.Strings(paths)
	cut := false
	if len(paths) > maxGuideFiles {
		paths = paths[:maxGuideFiles]
		cut = true
	}
	links := make([]guideLink, 0, len(paths))
	for _, item := range paths {
		links = append(links, guideLink{Path: item, Href: base + "/file?path=" + url.QueryEscape(item)})
	}
	return links, cut
}

func (h *handler) guestFile(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuestScope(w, r, "read", "propose", "apply")
	if !ok {
		return
	}
	reader, err := openWorkspaceReader(ws)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	file, err := reader.Blob(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = h.store.AddAudit(r.Context(), ws.ID, grant.ID, "view", file.Path, r.RemoteAddr, time.Now())
	h.render(w, "file", filePage{
		Repo:    ws.Name,
		Path:    file.Path,
		SHA:     file.SHA256,
		Content: file.Content,
	})
}

type filePage struct {
	Repo    string
	Path    string
	SHA     string
	Content string
}

func (h *handler) guestPage(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	h.render(w, "guest", guestPage{
		Repo:    ws.Name,
		Branch:  workspaceBranch(r, ws),
		Expires: grant.ExpiresAt.Format("02 Jan 2006 15:04 UTC"),
		API:     "/s/" + r.PathValue("token") + "/api",
	})
}

func (h *handler) guestTree(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	reader, err := openWorkspaceReader(ws)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "repository could not be read"})
		return
	}
	entries, err := reader.Tree(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "repository could not be read"})
		return
	}
	items := make([]treeItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, treeItem{Path: entry.Path, Type: guestEntryType(entry.Type), Size: int(entry.Size)})
	}
	_ = h.store.AddAudit(r.Context(), ws.ID, grant.ID, "tree", "", r.RemoteAddr, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"entries": items})
}

func (h *handler) guestBlob(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	reader, err := openWorkspaceReader(ws)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "file could not be read"})
		return
	}
	filePath := r.URL.Query().Get("path")
	file, err := reader.Blob(r.Context(), filePath)
	if errors.Is(err, workspace.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "file could not be read"})
		return
	}
	_ = h.store.AddAudit(r.Context(), ws.ID, grant.ID, "view", file.Path, r.RemoteAddr, time.Now())
	writeJSON(w, http.StatusOK, blobResponse{
		Path:    file.Path,
		Size:    int(file.Size),
		Content: file.Content,
	})
}

func (h *handler) resolveGuest(w http.ResponseWriter, r *http.Request) (store.Capability, store.Workspace, bool) {
	return h.resolveGuestScope(w, r, "read")
}

func (h *handler) resolveGuestScope(w http.ResponseWriter, r *http.Request, scopes ...string) (store.Capability, store.Workspace, bool) {
	if h.store == nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return store.Capability{}, store.Workspace{}, false
	}
	grant, err := h.store.FindCapability(r.Context(), capability.HashToken(r.PathValue("token")), time.Now())
	if err != nil || !scopeListed(grant.Scope, scopes) {
		if !h.limit.allow(clientKey(r), 30, time.Minute) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return store.Capability{}, store.Workspace{}, false
		}
		http.NotFound(w, r)
		return store.Capability{}, store.Workspace{}, false
	}
	ws, err := h.store.GetWorkspace(r.Context(), grant.WorkspaceID)
	if err != nil {
		http.NotFound(w, r)
		return store.Capability{}, store.Workspace{}, false
	}
	return grant, ws, true
}

func scopeListed(scope string, scopes []string) bool {
	for _, item := range scopes {
		if scope == item {
			return true
		}
	}
	return false
}

func openWorkspaceReader(ws store.Workspace) (*workspace.Reader, error) {
	operator, err := filter.NewPolicy(ws.Allow, ws.Deny)
	if err != nil {
		return nil, err
	}
	return workspace.New(ws.RootPath, policy.Options{
		HonorGitignore: ws.HonorGitignore,
		MaxFileBytes:   ws.MaxFileBytes,
		Operator:       operator,
	})
}

func workspaceBranch(r *http.Request, ws store.Workspace) string {
	meta, err := workspace.Inspect(r.Context(), ws.RootPath)
	if err != nil || meta.Branch == "" {
		return "HEAD"
	}
	return meta.Branch
}

func guestEntryType(kind string) string {
	if kind == "dir" {
		return "tree"
	}
	return "blob"
}

func guideEntriesFrom(entries []workspace.Entry) []guideEntry {
	out := make([]guideEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, guideEntry{Path: entry.Path, Type: guestEntryType(entry.Type)})
	}
	return out
}
