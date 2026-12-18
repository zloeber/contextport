package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/proposal"
	"github.com/zloeber/contextport/internal/store"
)

type proposalBody struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	AgentID        string `json:"agent_id"`
	ClientType     string `json:"client_type"`
	TaskRef        string `json:"task_ref"`
	IdempotencyKey string `json:"idempotency_key"`
	TTLSeconds     *int64 `json:"ttl_seconds"`
	Files          []struct {
		Path       string `json:"path"`
		Operation  string `json:"operation"`
		BaseSHA256 string `json:"base_sha256"`
		Content    string `json:"content"`
	} `json:"files"`
}

func (h *handler) proposalCreate(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	var body proposalBody
	if err := decodeJSON(r, &body); err != nil {
		writeDecodeErr(w, err)
		return
	}
	if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); key != "" {
		body.IdempotencyKey = key
	}
	in := proposal.Input{
		Title:          body.Title,
		Description:    body.Description,
		AgentID:        body.AgentID,
		ClientType:     body.ClientType,
		TaskRef:        body.TaskRef,
		IdempotencyKey: body.IdempotencyKey,
		Files:          make([]proposal.File, len(body.Files)),
	}
	if body.TTLSeconds != nil {
		in.TTL = time.Duration(*body.TTLSeconds) * time.Second
	}
	for i, file := range body.Files {
		in.Files[i] = proposal.File{Path: file.Path, Operation: file.Operation, BaseSHA256: file.BaseSHA256, Content: file.Content}
	}
	view, err := h.proposalService(opened.cap, true).Create(r.Context(), opened.ws, opened.cap, in)
	if err != nil {
		writeProposalErr(w, err)
		return
	}
	h.recordAudit(r, opened.ws.ID, opened.cap.ID, "proposal.create", "")
	writeJSON(w, http.StatusOK, view)
}

func (h *handler) proposalList(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	views, err := h.proposalService(opened.cap, false).List(r.Context(), opened.ws, opened.cap)
	if err != nil {
		writeProposalErr(w, err)
		return
	}
	if views == nil {
		views = []proposal.View{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": views})
}

func (h *handler) proposalInspect(w http.ResponseWriter, r *http.Request) {
	h.proposalRead(w, r, true)
}

func (h *handler) proposalStatus(w http.ResponseWriter, r *http.Request) {
	h.proposalRead(w, r, false)
}

func (h *handler) proposalRead(w http.ResponseWriter, r *http.Request, withDiff bool) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	view, err := h.proposalService(opened.cap, false).Inspect(r.Context(), opened.ws, opened.cap, r.PathValue("id"), withDiff)
	if err != nil {
		writeProposalErr(w, err)
		return
	}
	if withDiff {
		writeJSON(w, http.StatusOK, view)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                 view.ID,
		"status":             view.Status,
		"current_validation": view.CurrentValidation,
		"eligible":           view.Eligible,
		"awaiting_approval":  view.AwaitingApproval,
		"files":              view.Files,
		"conflicts":          view.Conflicts,
	})
}

func (h *handler) proposalValidate(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspace(w, r)
	if !ok {
		return
	}
	view, err := h.proposalService(opened.cap, false).Validate(r.Context(), opened.ws, opened.cap, r.PathValue("id"))
	if err != nil {
		writeProposalErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *handler) proposalApply(w http.ResponseWriter, r *http.Request) {
	opened, ok := h.openWorkspaceWrite(w, r)
	if !ok {
		return
	}
	result, err := h.proposalService(opened.cap, true).Apply(r.Context(), opened.ws, opened.cap, r.PathValue("id"))
	if err != nil {
		writeProposalErr(w, err)
		return
	}
	h.recordAudit(r, opened.ws.ID, opened.cap.ID, "proposal.apply", "")
	writeJSON(w, http.StatusOK, applyPayload(result))
}

func (h *handler) proposalService(cap store.Capability, bindActor bool) *proposal.Service {
	stager := h.stager()
	if bindActor {
		stager.ActorID = cap.ID
	}
	return &proposal.Service{Store: h.store, Stager: stager}
}

func (h *handler) stagerFor(cap store.Capability) *changeset.Stager {
	stager := h.stager()
	stager.ActorID = cap.ID
	return stager
}

func writeDecodeErr(w http.ResponseWriter, err error) {
	var max *http.MaxBytesError
	if errors.As(err, &max) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large"})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
}

func writeProposalErr(w http.ResponseWriter, err error) {
	if errors.Is(err, proposal.ErrIdempotency) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "idempotency_conflict"})
		return
	}
	if errors.Is(err, proposal.ErrTooManyFiles) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "too many files"})
		return
	}
	var batch *changeset.BatchRejection
	if errors.As(err, &batch) {
		writeJSON(w, batchStatus(batch.Files), map[string]any{
			"error": "rejected",
			"files": faultPayload(batch.Files),
		})
		return
	}
	writeChangesetErr(w, err)
}

func batchStatus(files []changeset.FileFault) int {
	if len(files) == 0 {
		return http.StatusUnprocessableEntity
	}
	allConflict := true
	allMalformed := true
	for _, file := range files {
		if file.Code != "conflict" {
			allConflict = false
		}
		if file.Code != "invalid" && file.Code != "clean" {
			allMalformed = false
		}
	}
	if allConflict {
		return http.StatusConflict
	}
	if allMalformed {
		return http.StatusBadRequest
	}
	return http.StatusUnprocessableEntity
}

func faultPayload(files []changeset.FileFault) []map[string]string {
	out := make([]map[string]string, 0, len(files))
	for _, file := range files {
		item := map[string]string{"code": file.Code, "status": "rejected"}
		if file.Code == "conflict" {
			item["status"] = "conflict"
		}
		if file.Operation != "" {
			item["operation"] = file.Operation
		}
		if rel, err := policy.Clean(file.Path); err == nil && rel == file.Path {
			item["path"] = rel
		}
		if file.CurrentSHA256 != "" {
			item["current_sha256"] = file.CurrentSHA256
		}
		out = append(out, item)
	}
	return out
}
