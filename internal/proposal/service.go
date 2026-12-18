// Package proposal stores immutable multi-file change sets.
// HTTP and any later adapter call this service. Creating a proposal does not apply it.
package proposal

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/store"
)

const (
	maxTitle = 200
	maxText  = 4000
	maxID    = 200
)

// ErrIdempotency means the key was already used for a different payload.
var ErrIdempotency = errors.New("idempotency conflict")

// ErrTooManyFiles means the payload has more than changeset.MaxProposalFiles files.
var ErrTooManyFiles = errors.New("too many files")

// File is one complete create or replace.
type File struct {
	Path       string
	Operation  string
	BaseSHA256 string
	Content    string
}

// Input is one proposal submission.
type Input struct {
	Title          string
	Description    string
	AgentID        string
	ClientType     string
	TaskRef        string
	IdempotencyKey string
	TTL            time.Duration
	Files          []File
}

// FileView is the stored file plus its current check.
type FileView struct {
	Path          string `json:"path"`
	Operation     string `json:"operation"`
	Status        string `json:"status"`
	Code          string `json:"code,omitempty"`
	BaseSHA256    string `json:"base_sha256,omitempty"`
	StagedSHA256  string `json:"staged_sha256,omitempty"`
	CurrentSHA256 string `json:"current_sha256,omitempty"`
}

// ConflictView names another proposal that wants the same path.
type ConflictView struct {
	Path       string `json:"path"`
	ProposalID string `json:"proposal_id"`
	EndpointID string `json:"endpoint_id"`
}

// View is a proposal without capability secrets or workspace filesystem paths.
type View struct {
	ID                string         `json:"id"`
	WorkspaceID       string         `json:"workspace_id"`
	EndpointID        string         `json:"endpoint_id"`
	EndpointName      string         `json:"endpoint_name,omitempty"`
	Status            string         `json:"status"`
	Title             string         `json:"title"`
	Description       string         `json:"description,omitempty"`
	AgentID           string         `json:"agent_id,omitempty"`
	ClientType        string         `json:"client_type,omitempty"`
	TaskRef           string         `json:"task_ref,omitempty"`
	IdempotencyKey    string         `json:"idempotency_key,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	BaseRevision      string         `json:"base_revision"`
	CurrentValidation string         `json:"current_validation"`
	Eligible          bool           `json:"eligible"`
	AwaitingApproval  bool           `json:"awaiting_approval"`
	InspectionPath    string         `json:"inspection_path"`
	Files             []FileView     `json:"files"`
	Conflicts         []ConflictView `json:"conflicts"`
	Diff              string         `json:"diff,omitempty"`
}

// Service is the transport-independent proposal API.
type Service struct {
	Store  *store.Store
	Stager *changeset.Stager
	Now    func() time.Time
}

// Create validates and stores one proposal. It does not write the work tree.
func (s *Service) Create(ctx context.Context, ws store.Workspace, actor store.Capability, in Input) (View, error) {
	if err := validateInput(in); err != nil {
		return View{}, err
	}
	actor, err := s.actor(ctx, actor.ID)
	if err != nil {
		return View{}, err
	}
	if actor.WorkspaceID != ws.ID || (!actor.Allows("propose") && !actor.Allows("apply")) {
		return View{}, changeset.ErrForbidden
	}
	sum := payloadHash(in)
	if in.IdempotencyKey != "" {
		existing, findErr := s.Store.FindChangesetByIdempotency(ctx, ws.ID, actor.ID, in.IdempotencyKey)
		if findErr == nil {
			return s.replay(ctx, ws, actor, existing, sum)
		}
		if !errors.Is(findErr, store.ErrNotFound) {
			return View{}, findErr
		}
	}
	ttl := in.TTL
	if ttl <= 0 {
		ttl = changeset.DefaultTTL()
	}
	cs, err := s.Stager.Submit(ctx, ws, actor.ID, ttl, toFiles(in.Files), store.ProposalMeta{
		Title:          strings.TrimSpace(in.Title),
		Description:    in.Description,
		AgentID:        in.AgentID,
		ClientType:     in.ClientType,
		TaskRef:        in.TaskRef,
		IdempotencyKey: in.IdempotencyKey,
		PayloadSHA256:  sum,
	})
	if errors.Is(err, store.ErrConflict) && in.IdempotencyKey != "" {
		existing, findErr := s.Store.FindChangesetByIdempotency(ctx, ws.ID, actor.ID, in.IdempotencyKey)
		if findErr == nil {
			return s.replay(ctx, ws, actor, existing, sum)
		}
	}
	if err != nil {
		return View{}, err
	}
	return s.present(ctx, ws, actor, cs, true, true)
}

// Inspect returns one sealed proposal the actor is allowed to see.
func (s *Service) Inspect(ctx context.Context, ws store.Workspace, actor store.Capability, id string, withDiff bool) (View, error) {
	actor, err := s.actor(ctx, actor.ID)
	if err != nil {
		return View{}, err
	}
	cs, err := s.Store.GetChangeset(ctx, id, ws.ID)
	if err != nil {
		return View{}, err
	}
	if err := allowRead(actor, cs, false); err != nil {
		return View{}, err
	}
	return s.present(ctx, ws, actor, cs, withDiff, false)
}

// Validate rechecks a proposal against the work tree without changing stored bytes.
func (s *Service) Validate(ctx context.Context, ws store.Workspace, actor store.Capability, id string) (View, error) {
	return s.Inspect(ctx, ws, actor, id, true)
}

// List returns sealed proposals this actor may inspect.
func (s *Service) List(ctx context.Context, ws store.Workspace, actor store.Capability) ([]View, error) {
	actor, err := s.actor(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	if !actor.Allows("inspect_proposals") {
		return nil, changeset.ErrForbidden
	}
	all, err := s.Store.ListChangesets(ctx)
	if err != nil {
		return nil, err
	}
	var out []View
	for _, cs := range all {
		if cs.WorkspaceID != ws.ID || cs.Kind != "proposal" || !cs.Sealed {
			continue
		}
		if cs.CapabilityID != actor.ID && !actor.InspectAll {
			continue
		}
		view, err := s.present(ctx, ws, actor, cs, false, false)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

// Apply rechecks the proposal and, when the capability and approval state allow it, writes the work tree.
func (s *Service) Apply(ctx context.Context, ws store.Workspace, actor store.Capability, id string) (changeset.Result, error) {
	actor, err := s.actor(ctx, actor.ID)
	if err != nil {
		return changeset.Result{}, err
	}
	cs, err := s.Store.GetChangeset(ctx, id, ws.ID)
	if err != nil {
		return changeset.Result{}, err
	}
	if cs.Kind != "proposal" || !cs.Sealed || cs.CapabilityID != actor.ID || cs.WorkspaceID != actor.WorkspaceID {
		return changeset.Result{}, store.ErrNotFound
	}
	if !actor.Allows("apply") && !actor.Allows("propose") {
		return changeset.Result{}, changeset.ErrForbidden
	}
	s.Stager.ActorID = actor.ID
	return s.Stager.Apply(ctx, ws, id, actor.Scope)
}

func (s *Service) replay(ctx context.Context, ws store.Workspace, actor store.Capability, cs store.Changeset, sum string) (View, error) {
	if len(cs.PayloadSHA256) != len(sum) || subtle.ConstantTimeCompare([]byte(cs.PayloadSHA256), []byte(sum)) != 1 {
		return View{}, ErrIdempotency
	}
	for attempt := 0; !cs.Sealed && attempt < 25; attempt++ {
		time.Sleep(20 * time.Millisecond)
		next, err := s.Store.GetChangeset(ctx, cs.ID, ws.ID)
		if err != nil {
			return View{}, err
		}
		cs = next
	}
	if !cs.Sealed {
		return View{}, ErrIdempotency
	}
	return s.present(ctx, ws, actor, cs, true, true)
}

func (s *Service) present(ctx context.Context, ws store.Workspace, actor store.Capability, cs store.Changeset, withDiff, ownerOK bool) (View, error) {
	if err := allowRead(actor, cs, ownerOK); err != nil {
		return View{}, err
	}
	records, err := s.Store.ListChangesetFiles(ctx, cs.ID)
	if err != nil {
		return View{}, err
	}
	if cs.AppliedAt != nil || cs.Status == "applied" {
		return s.appliedView(ctx, cs, records), nil
	}
	faults, err := s.Stager.Recheck(ctx, ws, cs.ID)
	if err != nil {
		return View{}, err
	}
	validation := validationState(faults)
	files := make([]FileView, 0, len(records))
	for _, record := range records {
		item := FileView{
			Path:         record.Path,
			Operation:    record.Operation,
			Status:       "ok",
			BaseSHA256:   record.BaseSHA256,
			StagedSHA256: record.StagedSHA256,
		}
		if fault, ok := faults[record.Path]; ok {
			item.Status = "conflict"
			if fault.Code != "conflict" && fault.Code != "missing" && fault.Code != "exists" {
				item.Status = "rejected"
			}
			item.Code = fault.Code
			item.CurrentSHA256 = fault.CurrentSHA256
		}
		files = append(files, item)
	}
	overlaps, err := s.Store.ListOverlaps(ctx, ws.ID, cs.ID)
	if err != nil {
		return View{}, err
	}
	conflicts := make([]ConflictView, 0, len(overlaps))
	for _, item := range overlaps {
		conflicts = append(conflicts, ConflictView{Path: item.Path, ProposalID: item.ProposalID, EndpointID: item.EndpointID})
	}
	name := ""
	if endpoint, err := s.Store.GetCapability(ctx, cs.CapabilityID); err == nil {
		name = endpoint.DisplayName
		if name == "" {
			name = endpoint.TokenPrefix
		}
	}
	view := View{
		ID:                cs.ID,
		WorkspaceID:       cs.WorkspaceID,
		EndpointID:        cs.CapabilityID,
		EndpointName:      name,
		Status:            cs.Status,
		Title:             cs.Title,
		Description:       cs.Description,
		AgentID:           cs.AgentID,
		ClientType:        cs.ClientType,
		TaskRef:           cs.TaskRef,
		IdempotencyKey:    cs.IdempotencyKey,
		CreatedAt:         cs.CreatedAt,
		BaseRevision:      cs.BaseRevision,
		CurrentValidation: validation,
		InspectionPath:    "/api/v1/proposals/" + cs.ID,
		Files:             files,
		Conflicts:         conflicts,
	}
	view.Eligible, view.AwaitingApproval = eligibility(actor, cs, validation)
	if withDiff {
		diff, diffErr := s.Stager.Diff(ctx, ws, cs.ID)
		if diffErr == nil {
			view.Diff = diff
		}
	}
	return view, nil
}

func (s *Service) appliedView(ctx context.Context, cs store.Changeset, records []store.ChangesetFile) View {
	files := make([]FileView, 0, len(records))
	for _, record := range records {
		files = append(files, FileView{
			Path:         record.Path,
			Operation:    record.Operation,
			Status:       "applied",
			BaseSHA256:   record.BaseSHA256,
			StagedSHA256: record.StagedSHA256,
		})
	}
	name := ""
	if endpoint, err := s.Store.GetCapability(ctx, cs.CapabilityID); err == nil {
		name = endpoint.DisplayName
		if name == "" {
			name = endpoint.TokenPrefix
		}
	}
	return View{
		ID:                cs.ID,
		WorkspaceID:       cs.WorkspaceID,
		EndpointID:        cs.CapabilityID,
		EndpointName:      name,
		Status:            cs.Status,
		Title:             cs.Title,
		Description:       cs.Description,
		AgentID:           cs.AgentID,
		ClientType:        cs.ClientType,
		TaskRef:           cs.TaskRef,
		IdempotencyKey:    cs.IdempotencyKey,
		CreatedAt:         cs.CreatedAt,
		BaseRevision:      cs.BaseRevision,
		CurrentValidation: "applied",
		InspectionPath:    "/api/v1/proposals/" + cs.ID,
		Files:             files,
		Conflicts:         []ConflictView{},
	}
}

func (s *Service) actor(ctx context.Context, id string) (store.Capability, error) {
	cap, err := s.Store.GetCapability(ctx, id)
	if err != nil {
		return store.Capability{}, err
	}
	if cap.Status(s.now()) != "active" {
		return store.Capability{}, store.ErrNotFound
	}
	return cap, nil
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func allowRead(actor store.Capability, cs store.Changeset, ownerOK bool) error {
	if cs.WorkspaceID != actor.WorkspaceID || cs.Kind != "proposal" || !cs.Sealed {
		return store.ErrNotFound
	}
	if cs.CapabilityID == actor.ID {
		if ownerOK || actor.Allows("inspect_proposals") {
			return nil
		}
		return changeset.ErrForbidden
	}
	if actor.Allows("inspect_proposals") && actor.InspectAll {
		return nil
	}
	return store.ErrNotFound
}

func eligibility(actor store.Capability, cs store.Changeset, validation string) (eligible, awaiting bool) {
	if cs.CapabilityID != actor.ID || validation != "ok" || cs.AppliedAt != nil || cs.Status == "applied" {
		return false, false
	}
	if actor.Allows("apply") {
		return true, false
	}
	if actor.Allows("propose") {
		if cs.ApprovedAt != nil {
			return true, false
		}
		return false, true
	}
	return false, false
}

func validationState(faults map[string]changeset.FileFault) string {
	if len(faults) == 0 {
		return "ok"
	}
	for _, fault := range faults {
		if fault.Code != "conflict" && fault.Code != "missing" && fault.Code != "exists" {
			return "rejected"
		}
	}
	return "conflict"
}

func validateInput(in Input) error {
	if strings.TrimSpace(in.Title) == "" || len(in.Title) > maxTitle || hasControl(in.Title, false) {
		return changeset.ErrInvalid
	}
	if len(in.Description) > maxText || hasControl(in.Description, true) {
		return changeset.ErrInvalid
	}
	for _, value := range []string{in.AgentID, in.ClientType, in.TaskRef, in.IdempotencyKey} {
		if len(value) > maxID || hasControl(value, false) {
			return changeset.ErrInvalid
		}
	}
	if len(in.Files) == 0 {
		return changeset.ErrInvalid
	}
	if len(in.Files) > changeset.MaxProposalFiles {
		return ErrTooManyFiles
	}
	return nil
}

func hasControl(value string, allowBreak bool) bool {
	for _, r := range value {
		if r == 0 || r == 0x7f {
			return true
		}
		if r < 0x20 {
			if allowBreak && (r == '\n' || r == '\t' || r == '\r') {
				continue
			}
			return true
		}
	}
	return false
}

func toFiles(in []File) []changeset.File {
	out := make([]changeset.File, len(in))
	for i, file := range in {
		out[i] = changeset.File{
			Path:       file.Path,
			Operation:  file.Operation,
			BaseSHA256: file.BaseSHA256,
			Content:    []byte(file.Content),
		}
	}
	return out
}

func payloadHash(in Input) string {
	h := sha256.New()
	writeLine := func(value string) {
		_, _ = h.Write([]byte(value))
		_, _ = h.Write([]byte{0})
	}
	writeLine(strings.TrimSpace(in.Title))
	writeLine(in.Description)
	writeLine(in.AgentID)
	writeLine(in.ClientType)
	writeLine(in.TaskRef)
	for _, file := range in.Files {
		writeLine(file.Path)
		writeLine(file.Operation)
		writeLine(strings.ToLower(file.BaseSHA256))
		writeLine(file.Content)
	}
	return hex.EncodeToString(h.Sum(nil))
}
