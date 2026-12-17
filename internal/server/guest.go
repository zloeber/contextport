package server

import (
	"errors"
	"net/http"
	"net/url"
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

type guidePage struct {
	Repo       string
	Branch     string
	Expires    string
	Intro      string
	TreeURL    string
	BlobURL    string
	BrowseURL  string
	Start      []string
	StartHrefs []string
	Map        []guideRow
	MapRest    bool
	MapEmpty   bool
	TreeError  bool
}

func (h *handler) guestGuide(w http.ResponseWriter, r *http.Request) {
	grant, ws, ok := h.resolveGuest(w, r)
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
	page.Map, page.MapRest = guideMap(guideEntries)
	page.MapEmpty = len(guideEntries) == 0
	_ = h.store.AddAudit(r.Context(), ws.ID, grant.ID, "guide", "", r.RemoteAddr, time.Now())
	h.render(w, "guide", page)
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
	if h.store == nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return store.Capability{}, store.Workspace{}, false
	}
	grant, err := h.store.FindCapability(r.Context(), capability.HashToken(r.PathValue("token")), time.Now())
	if err != nil || grant.Scope != "read" {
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
