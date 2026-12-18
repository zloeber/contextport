package changeset

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/workspace"
)

// FileFault is one file a proposal refused to store.
type FileFault struct {
	Path          string
	Operation     string
	Code          string
	CurrentSHA256 string
}

// BatchRejection means every file was checked and nothing was stored.
type BatchRejection struct {
	Files []FileFault
}

func (e *BatchRejection) Error() string {
	if e == nil {
		return "rejected"
	}
	return "rejected"
}

// Submit stages a whole proposal under the workspace lock, validates it, and seals it.
// A failure deletes the change set. The work tree is not modified.
func (s *Stager) Submit(ctx context.Context, ws store.Workspace, capabilityID string, ttl time.Duration, files []File, meta store.ProposalMeta) (store.Changeset, error) {
	if s == nil || s.Store == nil || s.DataDir == "" {
		return store.Changeset{}, errors.New("changeset stager is not configured")
	}
	if s.ActorID != "" && s.ActorID != capabilityID {
		return store.Changeset{}, store.ErrNotFound
	}
	if ttl <= 0 || ttl > maxTTL || len(files) == 0 || len(files) > MaxProposalFiles {
		return store.Changeset{}, ErrInvalid
	}
	unlock := lockWorkspace(ws.ID)
	defer unlock()
	if _, err := s.activeProposalActor(ctx, capabilityID); err != nil {
		return store.Changeset{}, err
	}
	faults, err := s.preflight(ctx, ws, capabilityID, files)
	if err != nil {
		return store.Changeset{}, err
	}
	if len(faults) > 0 {
		return store.Changeset{}, &BatchRejection{Files: faults}
	}
	revision, err := workspace.Inspect(ctx, ws.RootPath)
	if err != nil {
		return store.Changeset{}, errors.New("workspace unavailable")
	}
	meta.BaseRevision = revision.Head
	now := s.now()
	cs, err := s.Store.CreateProposal(ctx, ws.ID, capabilityID, now.Add(ttl), now, meta)
	if err != nil {
		return store.Changeset{}, err
	}
	for _, file := range files {
		if err := s.stageUnlocked(ctx, ws, cs.ID, file); err != nil {
			_ = s.deleteUnlocked(ctx, ws.ID, cs.ID)
			return store.Changeset{}, err
		}
	}
	if _, err := s.activeProposalActor(ctx, capabilityID); err != nil {
		_ = s.deleteUnlocked(ctx, ws.ID, cs.ID)
		return store.Changeset{}, err
	}
	if err := s.validateUnlocked(ctx, ws, cs.ID); err != nil {
		_ = s.deleteUnlocked(ctx, ws.ID, cs.ID)
		return store.Changeset{}, err
	}
	if err := s.Store.SealProposal(ctx, cs.ID, ws.ID); err != nil {
		_ = s.deleteUnlocked(ctx, ws.ID, cs.ID)
		return store.Changeset{}, err
	}
	return s.Store.GetChangeset(ctx, cs.ID, ws.ID)
}

// Recheck compares a sealed proposal with the current work tree. It does not change stored bytes.
func (s *Stager) Recheck(ctx context.Context, ws store.Workspace, id string) (map[string]FileFault, error) {
	if s == nil || s.Store == nil || s.DataDir == "" {
		return nil, errors.New("changeset stager is not configured")
	}
	cs, err := s.Store.GetChangeset(ctx, id, ws.ID)
	if err != nil {
		return nil, err
	}
	if !cs.ExpiresAt.After(s.now()) {
		return nil, store.ErrNotFound
	}
	files, err := s.Store.ListChangesetFiles(ctx, cs.ID)
	if err != nil {
		return nil, err
	}
	dir, err := s.stagingDir(cs.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]FileFault{}
	for _, file := range files {
		content, err := readStaged(dir, file.Path)
		if err != nil {
			return nil, err
		}
		if sha256Hex(content) != strings.ToLower(file.StagedSHA256) || int64(len(content)) != file.SizeBytes {
			return nil, errors.New("staged file does not match its record")
		}
		_, err = s.inspect(ws, File{
			Path:       file.Path,
			Operation:  file.Operation,
			BaseSHA256: file.BaseSHA256,
			Content:    content,
		}, true)
		if err == nil {
			if perr := s.rejectPrefix(ctx, cs.CapabilityID, file.Path); perr != nil {
				out[file.Path] = faultFrom(file.Path, file.Operation, perr)
			}
			continue
		}
		out[file.Path] = faultFrom(file.Path, file.Operation, err)
	}
	return out, nil
}

func (s *Stager) activeProposalActor(ctx context.Context, capabilityID string) (store.Capability, error) {
	cap, err := s.Store.GetCapability(ctx, capabilityID)
	if err != nil {
		return store.Capability{}, err
	}
	if cap.Status(s.now()) != "active" {
		return store.Capability{}, store.ErrNotFound
	}
	if !cap.Allows("propose") && !cap.Allows("apply") {
		return store.Capability{}, ErrForbidden
	}
	return cap, nil
}

func (s *Stager) preflight(ctx context.Context, ws store.Workspace, capabilityID string, files []File) ([]FileFault, error) {
	seen := map[string]struct{}{}
	var faults []FileFault
	for _, file := range files {
		if rejectedClientPath(file.Path) {
			faults = append(faults, FileFault{Operation: file.Operation, Code: "clean"})
			continue
		}
		rel, err := policy.Clean(file.Path)
		if err != nil {
			faults = append(faults, FileFault{Operation: file.Operation, Code: "clean"})
			continue
		}
		if _, ok := seen[rel]; ok {
			faults = append(faults, FileFault{Path: rel, Operation: file.Operation, Code: "duplicate"})
			continue
		}
		seen[rel] = struct{}{}
		if err := s.rejectPrefix(ctx, capabilityID, rel); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			faults = append(faults, faultFrom(rel, file.Operation, err))
			continue
		}
		_, err = s.inspect(ws, File{
			Path:       rel,
			Operation:  file.Operation,
			BaseSHA256: file.BaseSHA256,
			Content:    file.Content,
		}, true)
		if err != nil {
			faults = append(faults, faultFrom(rel, file.Operation, err))
		}
	}
	return faults, nil
}

func rejectedClientPath(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) || strings.Contains(raw, `\`) {
		return true
	}
	if filepath.IsAbs(raw) {
		return true
	}
	if len(raw) >= 2 && raw[1] == ':' {
		letter := raw[0]
		if (letter >= 'A' && letter <= 'Z') || (letter >= 'a' && letter <= 'z') {
			return true
		}
	}
	return false
}

func (s *Stager) rejectPrefix(ctx context.Context, capabilityID, raw string) error {
	if rejectedClientPath(raw) {
		return nil
	}
	rel, err := policy.Clean(raw)
	if err != nil {
		return nil
	}
	cap, err := s.Store.GetCapability(ctx, capabilityID)
	if err != nil {
		return err
	}
	if !cap.AllowsPath(rel) {
		return &Rejection{Code: "path-scope", Path: rel}
	}
	return nil
}

func faultFrom(path, operation string, err error) FileFault {
	fault := FileFault{Operation: operation, Code: "invalid"}
	if rel, cleanErr := policy.Clean(path); cleanErr == nil {
		fault.Path = rel
	}
	var rej *Rejection
	if errors.As(err, &rej) {
		fault.Code = rej.Code
		if rej.Path != "" {
			if rel, cleanErr := policy.Clean(rej.Path); cleanErr == nil {
				fault.Path = rel
			}
		}
		return fault
	}
	var conflict *Conflict
	if errors.As(err, &conflict) {
		fault.Code = "conflict"
		fault.CurrentSHA256 = conflict.CurrentSHA256
		if conflict.Path != "" {
			if rel, cleanErr := policy.Clean(conflict.Path); cleanErr == nil {
				fault.Path = rel
			}
		}
		return fault
	}
	if errors.Is(err, ErrInvalid) {
		fault.Code = "invalid"
	}
	return fault
}
