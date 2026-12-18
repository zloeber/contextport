package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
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
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Scope        string   `json:"scope"`
	Permissions  []string `json:"permissions"`
	PathPrefixes []string `json:"path_prefixes,omitempty"`
	InspectAll   bool     `json:"inspect_all"`
	ExpiresAt    string   `json:"expires_at"`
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
	mux.HandleFunc("POST /api/v1/changesets", h.changesetCreate)
	mux.HandleFunc("PUT /api/v1/changesets/{id}/files", h.changesetPutFile)
	mux.HandleFunc("POST /api/v1/changesets/{id}/validate", h.changesetValidate)
	mux.HandleFunc("GET /api/v1/changesets/{id}/diff", h.changesetDiff)
	mux.HandleFunc("POST /api/v1/changesets/{id}/apply", h.changesetApply)
	mux.HandleFunc("DELETE /api/v1/changesets/{id}", h.changesetDelete)
	mux.HandleFunc("POST /api/v1/proposals", h.proposalCreate)
	mux.HandleFunc("GET /api/v1/proposals", h.proposalList)
	mux.HandleFunc("GET /api/v1/proposals/{id}", h.proposalInspect)
	mux.HandleFunc("GET /api/v1/proposals/{id}/status", h.proposalStatus)
	mux.HandleFunc("POST /api/v1/proposals/{id}/validate", h.proposalValidate)
	mux.HandleFunc("POST /api/v1/proposals/{id}/apply", h.proposalApply)
}

func (h *handler) workspaceGet(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceRead(w, r)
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
	if writeScope(opened.cap.Scope) {
		h.recordAudit(r, opened.ws.ID, opened.cap.ID, "read", "")
	}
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
		Capability: capabilityBody(opened.cap),
	})
}

func (h *handler) workspaceTree(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceRead(w, r)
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
		if !opened.cap.Shows(entry.Path, entry.Type == "dir") {
			continue
		}
		out = append(out, workspaceTreeEntry{
			Path:   entry.Path,
			Type:   entry.Type,
			Size:   entry.Size,
			SHA256: entry.SHA256,
		})
	}
	if writeScope(opened.cap.Scope) {
		h.recordAudit(r, opened.ws.ID, opened.cap.ID, "read", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

func (h *handler) workspaceBlob(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceRead(w, r)
	if !ok {
		return
	}
	blob, err := opened.rd.Blob(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writeWorkspaceReadErr(w, err)
		return
	}
	if !opened.cap.AllowsPath(blob.Path) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": workspaceNotFound})
		return
	}
	if writeScope(opened.cap.Scope) {
		h.recordAudit(r, opened.ws.ID, opened.cap.ID, "read", blob.Path)
	}
	writeJSON(w, http.StatusOK, workspaceBlobBody{
		Path:    blob.Path,
		Size:    blob.Size,
		SHA256:  blob.SHA256,
		Content: blob.Content,
	})
}

func (h *handler) workspaceSearch(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceRead(w, r)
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
		if !opened.cap.AllowsPath(match.Path) {
			continue
		}
		out = append(out, workspaceMatch{Path: match.Path, Line: match.Line, Snippet: match.Snippet})
	}
	if writeScope(opened.cap.Scope) {
		h.recordAudit(r, opened.ws.ID, opened.cap.ID, "read", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
}

func (h *handler) workspaceStatus(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceRead(w, r)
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
		if !opened.cap.AllowsPath(entry.Path) {
			continue
		}
		entries = append(entries, workspaceStatusEntry{Path: entry.Path, Code: entry.Code})
	}
	if writeScope(opened.cap.Scope) {
		h.recordAudit(r, opened.ws.ID, opened.cap.ID, "read", "")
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
	found, err := h.store.FindCapability(r.Context(), capability.HashToken(raw), time.Now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return workspaceGate{}, false
		}
		writeWorkspaceFailure(w)
		return workspaceGate{}, false
	}
	if !found.Allows("read") && !found.Allows("propose") && !found.Allows("apply") && !found.Allows("inspect_proposals") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": workspaceForbidden})
		return workspaceGate{}, false
	}
	_ = h.store.TouchCapability(r.Context(), found.ID, time.Now())
	ws, err := h.store.GetWorkspace(r.Context(), found.WorkspaceID)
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
	return workspaceGate{ws: ws, cap: found, rd: reader}, true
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

func (h *handler) openWorkspaceRead(w http.ResponseWriter, r *http.Request) (workspaceGate, bool) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return workspaceGate{}, false
	}
	if !opened.cap.Allows("read") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": workspaceForbidden})
		return workspaceGate{}, false
	}
	return opened, true
}

func capabilityBody(cap store.Capability) workspaceCapabilityBody {
	return workspaceCapabilityBody{
		ID:           cap.ID,
		Name:         cap.DisplayName,
		Scope:        cap.Scope,
		Permissions:  cap.PermissionList(),
		PathPrefixes: cap.PrefixList(),
		InspectAll:   cap.InspectAll,
		ExpiresAt:    cap.ExpiresAt.UTC().Format(time.RFC3339),
	}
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

func (h *handler) changesetCreate(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		TTLSeconds *int64 `json:"ttl_seconds"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	ttl := changeset.DefaultTTL()
	if body.TTLSeconds != nil {
		maxSeconds := int64(changeset.MaxTTL() / time.Second)
		if *body.TTLSeconds <= 0 || *body.TTLSeconds > maxSeconds {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		ttl = time.Duration(*body.TTLSeconds) * time.Second
	}
	cs, err := h.stagerFor(opened.cap).Create(r.Context(), opened.ws.ID, opened.cap.ID, ttl)
	if err != nil {
		writeChangesetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"id":         cs.ID,
		"status":     cs.Status,
		"expires_at": cs.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

func (h *handler) changesetPutFile(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	var body struct {
		Path       string `json:"path"`
		Operation  string `json:"operation"`
		BaseSHA256 string `json:"base_sha256"`
		Content    string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	file := changeset.File{
		Path:       body.Path,
		Operation:  body.Operation,
		BaseSHA256: body.BaseSHA256,
		Content:    []byte(body.Content),
	}
	if err := h.stagerFor(opened.cap).Stage(r.Context(), opened.ws, r.PathValue("id"), file); err != nil {
		writeChangesetErr(w, err)
		return
	}
	payload := map[string]string{"operation": body.Operation}
	if relativeAPIPath(body.Path) {
		payload["path"] = body.Path
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *handler) changesetValidate(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := h.stagerFor(opened.cap).Validate(r.Context(), opened.ws, id); err != nil {
		writeChangesetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "validated"})
}

func (h *handler) changesetDiff(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	diff, err := h.stagerFor(opened.cap).Diff(r.Context(), opened.ws, r.PathValue("id"))
	if err != nil {
		writeChangesetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}

func (h *handler) changesetApply(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	result, err := h.stagerFor(opened.cap).Apply(r.Context(), opened.ws, r.PathValue("id"), opened.cap.Scope)
	if err != nil {
		writeChangesetErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, applyPayload(result))
}

func (h *handler) changesetDelete(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	if err := h.stagerFor(opened.cap).Delete(r.Context(), opened.ws.ID, r.PathValue("id")); err != nil {
		writeChangesetErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) stager() *changeset.Stager {
	return &changeset.Stager{
		Store:                  h.store,
		DataDir:                h.cfg.Storage.DataDir,
		AllowVCSMetadataWrites: h.cfg.AllowVCSMetadataWrites,
	}
}

func writeScope(scope string) bool {
	return scope == "propose" || scope == "apply"
}

func (h *handler) recordAudit(r *http.Request, workspaceID, publicationID, action, rel string) {
	if h.store == nil {
		return
	}
	if rel != "" {
		cleaned, err := policy.Clean(rel)
		if err != nil || cleaned != rel || filepath.IsAbs(rel) {
			rel = ""
		}
	}
	_ = h.store.AddAudit(r.Context(), workspaceID, publicationID, action, rel, r.RemoteAddr, time.Now())
}

func (h *handler) openWorkspaceWrite(w http.ResponseWriter, r *http.Request) (workspaceGate, bool) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return workspaceGate{}, false
	}
	if !opened.cap.Allows("propose") && !opened.cap.Allows("apply") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": workspaceForbidden})
		return workspaceGate{}, false
	}
	return opened, true
}

func decodeJSON(r *http.Request, dest any) error {
	if r.Body == nil {
		return nil
	}
	err := json.NewDecoder(r.Body).Decode(dest)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func writeChangesetErr(w http.ResponseWriter, err error) {
	var rolled *changeset.Rollback
	if errors.As(err, &rolled) {
		writeRollback(w, rolled)
		return
	}
	if errors.Is(err, changeset.ErrForbidden) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": workspaceForbidden})
		return
	}
	if errors.Is(err, changeset.ErrNotValidated) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "not validated"})
		return
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, changeset.ErrHidden) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": workspaceNotFound})
		return
	}
	if errors.Is(err, changeset.ErrInvalid) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	var rej *changeset.Rejection
	if errors.As(err, &rej) {
		payload := map[string]string{"code": rej.Code}
		if relativeAPIPath(rej.Path) {
			payload["path"] = rej.Path
		}
		writeJSON(w, http.StatusUnprocessableEntity, payload)
		return
	}
	var conflict *changeset.Conflict
	if errors.As(err, &conflict) {
		payload := map[string]string{"error": "conflict", "current_sha256": conflict.CurrentSHA256}
		if relativeAPIPath(conflict.Path) {
			payload["path"] = conflict.Path
		}
		writeJSON(w, http.StatusConflict, payload)
		return
	}
	writeWorkspaceFailure(w)
}

func writeRollback(w http.ResponseWriter, rolled *changeset.Rollback) {
	code := http.StatusConflict
	if rolled.Status == "inconsistent" {
		code = http.StatusInternalServerError
	} else if errors.Is(rolled.Cause, changeset.ErrHidden) {
		code = http.StatusNotFound
	} else {
		var rej *changeset.Rejection
		if errors.As(rolled.Cause, &rej) {
			code = http.StatusUnprocessableEntity
		}
	}
	payload := map[string]any{
		"status":      rolled.Status,
		"rolled_back": rolled.RolledBack,
		"files":       applyFiles(rolled.Files),
	}
	if code == http.StatusNotFound {
		for _, file := range rolled.Files {
			if file.CurrentSHA256 != "" || file.ResultSHA256 != "" {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": workspaceNotFound})
				return
			}
		}
	}
	writeJSON(w, code, payload)
}

func applyPayload(result changeset.Result) map[string]any {
	return map[string]any{
		"status":      result.Status,
		"diff":        result.Diff,
		"rolled_back": result.RolledBack,
		"files":       applyFiles(result.Files),
	}
}

func applyFiles(files []changeset.FileResult) []map[string]string {
	out := make([]map[string]string, 0, len(files))
	for _, file := range files {
		if !relativeAPIPath(file.Path) {
			continue
		}
		item := map[string]string{"path": file.Path, "status": file.Status}
		if file.ResultSHA256 != "" {
			item["result_sha256"] = file.ResultSHA256
		}
		if file.CurrentSHA256 != "" {
			item["current_sha256"] = file.CurrentSHA256
		}
		out = append(out, item)
	}
	return out
}

func relativeAPIPath(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, `\`) || strings.ContainsRune(rel, 0) {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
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
