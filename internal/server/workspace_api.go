package server

import (
	"errors"
	"net/http"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/workspace"
)

const (
	workspaceNotFound      = "not found"
	workspaceReadError     = "workspace could not be read"
	workspaceInvalidSearch = "invalid search"
	workspaceForbidden     = "forbidden"
)

// workspacePolicyRules are the path-policy steps, in order, from the local
// workspace spec. They are identifiers, not operator allow/deny patterns.
var workspacePolicyRules = []string{
	"clean",
	"mandatory-deny",
	"gitignore",
	"operator",
	"symlink",
	"size",
	"binary",
	"secretscan",
}

type workspaceResponse struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Branch     string                  `json:"branch"`
	Head       string                  `json:"head"`
	Dirty      bool                    `json:"dirty"`
	Policy     workspacePolicyBody     `json:"policy"`
	Capability workspaceCapabilityBody `json:"capability"`
}

type workspacePolicyBody struct {
	HonorGitignore bool     `json:"honor_gitignore"`
	MaxFileBytes   int64    `json:"max_file_bytes"`
	Binary         string   `json:"binary"`
	Rules          []string `json:"rules"`
}

type workspaceCapabilityBody struct {
	Scope     string `json:"scope"`
	ExpiresAt string `json:"expires_at"`
}

type workspaceTreeEntry struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

type workspaceBlobBody struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Content string `json:"content"`
}

type workspaceMatch struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

type workspaceStatusBody struct {
	Branch  string                 `json:"branch"`
	Head    string                 `json:"head"`
	Dirty   bool                   `json:"dirty"`
	Entries []workspaceStatusEntry `json:"entries"`
}

type workspaceStatusEntry struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

type workspaceGate struct {
	ws  store.Workspace
	cap store.Capability
	rd  *workspace.Reader
}

func registerWorkspaceAPI(mux *http.ServeMux, h *handler) {
	mux.HandleFunc("GET /api/v1/workspace", h.workspaceGet)
	mux.HandleFunc("GET /api/v1/tree", h.workspaceTree)
	mux.HandleFunc("GET /api/v1/blob", h.workspaceBlob)
	mux.HandleFunc("GET /api/v1/search", h.workspaceSearch)
	mux.HandleFunc("GET /api/v1/status", h.workspaceStatus)
}

func (h *handler) workspaceGet(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	meta, err := opened.rd.Status(r.Context())
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	rules := make([]string, len(workspacePolicyRules))
	copy(rules, workspacePolicyRules)
	writeJSON(w, http.StatusOK, workspaceResponse{
		ID:     opened.ws.ID,
		Name:   opened.ws.Name,
		Branch: meta.Branch,
		Head:   meta.Head,
		Dirty:  meta.Dirty,
		Policy: workspacePolicyBody{
			HonorGitignore: opened.ws.HonorGitignore,
			MaxFileBytes:   opened.ws.MaxFileBytes,
			Binary:         "deny",
			Rules:          rules,
		},
		Capability: workspaceCapabilityBody{
			Scope:     opened.cap.Scope,
			ExpiresAt: opened.cap.ExpiresAt.UTC().Format(time.RFC3339),
		},
	})
}

func (h *handler) workspaceTree(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	entries, err := opened.rd.Tree(r.Context())
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	out := make([]workspaceTreeEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, workspaceTreeEntry{
			Path:   entry.Path,
			Type:   entry.Type,
			Size:   entry.Size,
			SHA256: entry.SHA256,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

func (h *handler) workspaceBlob(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	blob, err := opened.rd.Blob(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, workspaceBlobBody{
		Path:    blob.Path,
		Size:    blob.Size,
		SHA256:  blob.SHA256,
		Content: blob.Content,
	})
}

func (h *handler) workspaceSearch(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	max, ok := searchLimit(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": workspaceInvalidSearch})
		return
	}
	matches, err := opened.rd.Search(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("path"), r.URL.Query().Get("regex") == "1", max)
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	out := make([]workspaceMatch, 0, len(matches))
	for _, match := range matches {
		out = append(out, workspaceMatch{Path: match.Path, Line: match.Line, Snippet: match.Snippet})
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
}

func (h *handler) workspaceStatus(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	meta, err := opened.rd.Status(r.Context())
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	entries := make([]workspaceStatusEntry, 0, len(meta.Entries))
	for _, entry := range meta.Entries {
		entries = append(entries, workspaceStatusEntry{Path: entry.Path, Code: entry.Code})
	}
	writeJSON(w, http.StatusOK, workspaceStatusBody{
		Branch:  meta.Branch,
		Head:    meta.Head,
		Dirty:   meta.Dirty,
		Entries: entries,
	})
}

func (h *handler) openWorkspace(w http.ResponseWriter, r *http.Request) (workspaceGate, bool) {
	if h.store == nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return workspaceGate{}, false
	}
	raw, ok := bearerToken(r)
	if !ok {
		http.NotFound(w, r)
		return workspaceGate{}, false
	}
	capability, err := h.store.FindCapability(r.Context(), publish.HashToken(raw), time.Now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return workspaceGate{}, false
		}
		writeWorkspaceFailure(w)
		return workspaceGate{}, false
	}
	if !workspaceReadScope(capability.Scope) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": workspaceForbidden})
		return workspaceGate{}, false
	}
	ws, err := h.store.GetWorkspace(r.Context(), capability.WorkspaceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return workspaceGate{}, false
		}
		writeWorkspaceFailure(w)
		return workspaceGate{}, false
	}
	operator, err := filter.NewPolicy(ws.Allow, ws.Deny)
	if err != nil {
		writeWorkspaceFailure(w)
		return workspaceGate{}, false
	}
	reader, err := workspace.New(ws.RootPath, policy.Options{
		HonorGitignore: ws.HonorGitignore,
		MaxFileBytes:   ws.MaxFileBytes,
		Operator:       operator,
	})
	if err != nil {
		writeWorkspaceFailure(w)
		return workspaceGate{}, false
	}
	return workspaceGate{ws: ws, cap: capability, rd: reader}, true
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, rest, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(rest)
	if token == "" || strings.ContainsAny(token, " \t") {
		return "", false
	}
	return token, true
}

func workspaceReadScope(scope string) bool {
	switch scope {
	case "read", "propose", "apply":
		return true
	default:
		return false
	}
}

func searchLimit(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("max")
	if raw == "" {
		return 50, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

func writeWorkspaceFailure(w http.ResponseWriter) {
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": workspaceReadError})
}

func writeWorkspaceReadErr(w http.ResponseWriter, err error) {
	if errors.Is(err, workspace.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": workspaceNotFound})
		return
	}
	var syntaxErr *syntax.Error
	if errors.As(err, &syntaxErr) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": workspaceInvalidSearch})
		return
	}
	writeWorkspaceFailure(w)
}
