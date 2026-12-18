package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/capability"
	"github.com/zloeber/contextport/internal/store"
)

func (h *handler) createEndpoint(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("display_name"))
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "\r\n") {
		h.redirect(w, r, "error", "Name the endpoint in one line of at most 80 characters.")
		return
	}
	description := strings.TrimSpace(r.FormValue("description"))
	if len(description) > 400 {
		h.redirect(w, r, "error", "The description is too long.")
		return
	}
	perms, inspectAll := formPermissions(r)
	if inspectAll {
		perms = append(perms, "inspect_proposals")
	}
	stored, scope, err := store.NormalizePermissions(perms)
	if err != nil {
		h.redirect(w, r, "error", "Choose at least one permission. Apply is off unless you check it.")
		return
	}
	prefixes, err := store.NormalizePrefixes(splitList(r.FormValue("path_prefixes")))
	if err != nil {
		h.redirect(w, r, "error", "A path restriction must be a relative path inside the workspace.")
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
		h.redirect(w, r, "error", riskFlash("Endpoint blocked. The scan found high-risk files", views, result.ContentCut))
		return
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	now := time.Now()
	if _, err := h.store.CreateEndpoint(r.Context(), store.EndpointInput{
		WorkspaceID:  ws.ID,
		Hash:         hash,
		Prefix:       prefix,
		DisplayName:  name,
		Description:  description,
		Permissions:  stored,
		Scope:        scope,
		PathPrefixes: prefixes,
		InspectAll:   inspectAll,
		Expires:      now.Add(ttl),
		Now:          now,
	}); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.setReveal(w, r, scope, raw)
	h.redirect(w, r, "notice", "Endpoint created. Copy the link now. The secret will not be shown again.")
}

func (h *handler) rotateEndpoint(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	current, err := h.store.GetCapability(r.Context(), r.PathValue("id"))
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	raw, hash, prefix, err := capability.NewToken()
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if _, err := h.store.RotateCapability(r.Context(), current.ID, hash, prefix, time.Now()); err != nil {
		h.redirect(w, r, "error", "That endpoint is not active.")
		return
	}
	h.setReveal(w, r, current.Scope, raw)
	h.redirect(w, r, "notice", "Endpoint token rotated. Copy the new link now. The previous link no longer works.")
}

func (h *handler) updateEndpoint(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	current, err := h.store.GetCapability(r.Context(), r.PathValue("id"))
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	name := strings.TrimSpace(r.FormValue("display_name"))
	if name == "" {
		name = current.DisplayName
	}
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "\r\n") {
		h.redirect(w, r, "error", "Name the endpoint in one line of at most 80 characters.")
		return
	}
	description := strings.TrimSpace(r.FormValue("description"))
	if description == "" {
		description = current.Description
	}
	perms, inspectAll := formPermissions(r)
	if inspectAll {
		perms = append(perms, "inspect_proposals")
	}
	stored, scope, err := store.NormalizePermissions(perms)
	if err != nil {
		h.redirect(w, r, "error", "Choose at least one permission. Apply is off unless you check it.")
		return
	}
	prefixes, err := store.NormalizePrefixes(splitList(r.FormValue("path_prefixes")))
	if err != nil {
		h.redirect(w, r, "error", "A path restriction must be a relative path inside the workspace.")
		return
	}
	if _, err := h.store.UpdateEndpoint(r.Context(), current.ID, name, description, stored, scope, prefixes, inspectAll); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Endpoint permissions updated. Other endpoints were left unchanged.")
}

func (h *handler) changesetDiscard(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	cs, err := h.store.FindChangeset(r.Context(), r.PathValue("id"))
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	if err := h.stager().Delete(r.Context(), cs.WorkspaceID, cs.ID); err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	h.redirect(w, r, "notice", "Proposal discarded. The workspace files were not changed.")
}

func formPermissions(r *http.Request) (names []string, inspectAll bool) {
	if r.FormValue("perm_read") == "1" {
		names = append(names, "read")
	}
	if r.FormValue("perm_propose") == "1" {
		names = append(names, "propose")
	}
	if r.FormValue("perm_inspect") == "1" {
		names = append(names, "inspect_proposals")
	}
	if r.FormValue("perm_apply") == "1" {
		names = append(names, "apply")
	}
	return names, r.FormValue("perm_inspect_all") == "1"
}

func splitList(raw string) []string {
	raw = strings.ReplaceAll(raw, "\n", ",")
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
