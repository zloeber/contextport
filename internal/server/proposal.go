package server

import (
	"bufio"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/store"
)

type proposalFile struct {
	Path      string
	Operation string
	BaseSHA   string
	Content   string
}

func parseProposal(text string) ([]proposalFile, error) {
	var files []proposalFile
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	var current *proposalFile
	var body strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if current == nil {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parsed, ok := parseProposalHeader(line)
			if !ok {
				continue
			}
			current = &parsed
			body.Reset()
			continue
		}
		if line == "CONTEXTPORT-END" {
			if body.Len() > 0 {
				body.WriteByte('\n')
			}
			current.Content = body.String()
			if strings.TrimSpace(current.Content) == "" {
				return nil, errors.New("empty file")
			}
			files = append(files, *current)
			if len(files) > 20 {
				return nil, errors.New("too many files")
			}
			current = nil
			continue
		}
		if body.Len() > 0 {
			body.WriteByte('\n')
		}
		body.WriteString(line)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if current != nil || len(files) == 0 {
		return nil, errors.New("incomplete proposal")
	}
	return files, nil
}

func parseProposalHeader(line string) (proposalFile, bool) {
	const prefix = "CONTEXTPORT-FILE "
	if !strings.HasPrefix(line, prefix) {
		return proposalFile{}, false
	}
	rest := strings.TrimSpace(line[len(prefix):])
	path, mode, ok := strings.Cut(rest, " ")
	if !ok || path == "" || strings.Contains(path, "..") {
		return proposalFile{}, false
	}
	if mode == "create" {
		return proposalFile{Path: path, Operation: "create"}, true
	}
	sum, ok := strings.CutPrefix(mode, "sha256:")
	if !ok || !hex64(sum) {
		return proposalFile{}, false
	}
	return proposalFile{Path: path, Operation: "replace", BaseSHA: strings.ToLower(sum)}, true
}

func (h *handler) stageProposal(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.guardPost(w, r); !ok {
		return
	}
	files, err := parseProposal(r.FormValue("proposal"))
	if err != nil {
		h.redirect(w, r, "error", "The reply needs one or more CONTEXTPORT-FILE blocks, each closed by CONTEXTPORT-END.")
		return
	}
	ws, err := h.store.GetWorkspace(r.Context(), r.FormValue("workspace_id"))
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	caps, err := h.store.ListCapabilities(r.Context())
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	grant, ok := pickWriteCapability(caps, ws.ID, time.Now())
	if !ok {
		h.redirect(w, r, "error", "Create a propose or apply link for this workspace before staging a reply.")
		return
	}
	cs, err := h.stager().Create(r.Context(), ws.ID, grant.ID, 24*time.Hour)
	if err != nil {
		h.redirect(w, r, "error", cleanError(err))
		return
	}
	for _, file := range files {
		err = h.stager().Stage(r.Context(), ws, cs.ID, changeset.File{
			Path:       file.Path,
			Operation:  file.Operation,
			BaseSHA256: file.BaseSHA,
			Content:    []byte(file.Content),
		})
		if err != nil {
			_ = h.stager().Delete(r.Context(), ws.ID, cs.ID)
			h.redirect(w, r, "error", "A file in the reply could not be staged. Nothing was kept.")
			return
		}
	}
	if err := h.stager().Validate(r.Context(), ws, cs.ID); err != nil {
		_ = h.stager().Delete(r.Context(), ws.ID, cs.ID)
		h.redirect(w, r, "error", "The reply does not match the current files. Open the file page again and copy its sha256.")
		return
	}
	h.redirect(w, r, "notice", "Staged the chat reply. Approve the change set below.")
}

func hex64(sum string) bool {
	if len(sum) != 64 {
		return false
	}
	for i := 0; i < len(sum); i++ {
		c := sum[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func pickWriteCapability(caps []store.Capability, workspaceID string, now time.Time) (store.Capability, bool) {
	var propose store.Capability
	var apply store.Capability
	havePropose := false
	haveApply := false
	for _, item := range caps {
		if item.WorkspaceID != workspaceID || item.Status(now) != "active" {
			continue
		}
		switch item.Scope {
		case "propose":
			if !havePropose || item.CreatedAt.After(propose.CreatedAt) {
				propose = item
				havePropose = true
			}
		case "apply":
			if !haveApply || item.CreatedAt.After(apply.CreatedAt) {
				apply = item
				haveApply = true
			}
		}
	}
	if havePropose {
		return propose, true
	}
	if haveApply {
		return apply, true
	}
	return store.Capability{}, false
}
