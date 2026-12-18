package changeset

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/store"
)

// ErrForbidden is returned when a propose capability applies before approval.
var ErrForbidden = errors.New("forbidden")

// ErrNotValidated is returned when an apply capability applies before validation.
var ErrNotValidated = errors.New("changeset is not validated")

// Result is a successful apply.
type Result struct {
	Status     string
	Diff       string
	RolledBack bool
	Files      []FileResult
}

// FileResult is the outcome of one staged path.
type FileResult struct {
	Path          string
	Status        string
	ResultSHA256  string
	CurrentSHA256 string
}

// Rollback is an apply that renamed at least one file and then failed.
// RolledBack is false when a backup could not be restored.
type Rollback struct {
	RolledBack bool
	Status     string
	Files      []FileResult
	Cause      error
}

func (e *Rollback) Error() string {
	if e == nil || e.Status == "" || e.Status == "rolled_back" {
		return "rolled back"
	}
	return e.Status
}

func (e *Rollback) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// applyHook is a test seam. Production leaves it unset.
type applyHookState struct {
	mu          sync.Mutex
	afterRename func(string)
	failRestore bool
}

var applyHook applyHookState

func (h *applyHookState) setAfterRename(fn func(string)) {
	h.mu.Lock()
	h.afterRename = fn
	h.mu.Unlock()
}

func (h *applyHookState) setFailRestore(fail bool) {
	h.mu.Lock()
	h.failRestore = fail
	h.mu.Unlock()
}

func (h *applyHookState) after(rel string) {
	h.mu.Lock()
	fn := h.afterRename
	h.mu.Unlock()
	if fn != nil {
		fn(rel)
	}
}

func (h *applyHookState) restoreFailed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.failRestore
}

var workspaceLocks sync.Map

func lockWorkspace(id string) func() {
	value, _ := workspaceLocks.LoadOrStore(id, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Apply revalidates every staged file and replaces work-tree files under the
// workspace lock. propose requires approved_at. apply may start from validated.
// A failure before the first rename writes nothing. A later failure restores
// backups.
func (s *Stager) Apply(ctx context.Context, ws store.Workspace, id, scope string) (Result, error) {
	if s == nil || s.Store == nil || s.DataDir == "" {
		return Result{}, errors.New("changeset stager is not configured")
	}
	unlock := lockWorkspace(ws.ID)
	defer unlock()

	cs, err := s.changeset(ctx, ws.ID, id)
	if err != nil {
		return Result{}, err
	}
	if cs.Kind == "proposal" {
		actor, err := s.activeProposalActor(ctx, cs.CapabilityID)
		if err != nil {
			return Result{}, err
		}
		scope = actor.Scope
	}
	if err := allowApply(cs, scope); err != nil {
		return Result{}, err
	}
	if err := s.validateUnlocked(ctx, ws, id); err != nil {
		return Result{}, err
	}
	plan, diff, err := s.plan(ctx, ws, id)
	if err != nil {
		return Result{}, err
	}
	fresh, err := s.changeset(ctx, ws.ID, id)
	if err != nil {
		return Result{}, err
	}
	if scope == "propose" && !approvedDigest(fresh, plan) {
		return Result{}, ErrForbidden
	}
	cs = fresh
	root, err := policy.Open(ws.RootPath)
	if err != nil {
		return Result{}, errors.New("workspace unavailable")
	}

	done := make([]installed, 0, len(plan))
	results := make([]FileResult, len(plan))
	for i, file := range plan {
		results[i] = FileResult{Path: file.rel, Status: "unchanged"}
		if err := s.recheck(ws, file); err != nil {
			if len(done) == 0 {
				return Result{}, err
			}
			return Result{}, s.undo(ctx, cs, done, results, i, err)
		}
		item, err := install(root, file)
		if err != nil {
			if len(done) == 0 {
				return Result{}, err
			}
			return Result{}, s.undo(ctx, cs, done, results, i, err)
		}
		done = append(done, item)
		results[i] = FileResult{Path: file.rel, Status: "applied", ResultSHA256: sha256Hex(file.content)}
		applyHook.after(file.rel)
	}

	for _, file := range results {
		if file.ResultSHA256 == "" {
			continue
		}
		if err := s.Store.SetChangesetFileResult(ctx, cs.ID, file.Path, file.ResultSHA256); err != nil {
			return Result{}, s.undo(ctx, cs, done, results, -1, err)
		}
	}
	if err := s.Store.UpdateChangesetStatus(ctx, cs.ID, ws.ID, "applied", "", "", s.now()); err != nil {
		return Result{}, s.undo(ctx, cs, done, results, -1, err)
	}
	if err := discardBackups(done); err != nil {
		return Result{}, errors.New("remove backup")
	}
	dir, err := s.stagingDir(cs.ID)
	if err != nil {
		return Result{}, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return Result{}, errors.New("remove staging directory")
	}
	s.recordAudit(ctx, cs.WorkspaceID, cs.CapabilityID, "apply")
	return Result{Status: "applied", Diff: diff, Files: results}, nil
}

func approvedDigest(cs store.Changeset, plan []plannedFile) bool {
	if cs.ApprovedAt == nil || cs.ApprovalDigest == "" {
		return false
	}
	files := make([]store.ChangesetFile, len(plan))
	for i, file := range plan {
		files[i] = store.ChangesetFile{
			Path:         file.rel,
			Operation:    file.operation,
			BaseSHA256:   file.base,
			StagedSHA256: sha256Hex(file.content),
		}
	}
	return store.DigestFiles(files) == cs.ApprovalDigest
}

func (s *Stager) recordAudit(ctx context.Context, workspaceID, capabilityID, action string) {
	if s == nil || s.Store == nil {
		return
	}
	_ = s.Store.AddAudit(ctx, workspaceID, capabilityID, action, "", "", s.now())
}

func allowApply(cs store.Changeset, scope string) error {
	if cs.AppliedAt != nil || cs.Status == "applied" || cs.Status == "inconsistent" {
		return ErrInvalid
	}
	switch scope {
	case "propose":
		if cs.ApprovedAt == nil {
			return ErrForbidden
		}
		return nil
	case "apply":
		if cs.Status == "validated" || cs.Status == "approved" || cs.ApprovedAt != nil {
			return nil
		}
		return ErrNotValidated
	default:
		return ErrForbidden
	}
}

type plannedFile struct {
	rel       string
	operation string
	base      string
	content   []byte
}

func (s *Stager) plan(ctx context.Context, ws store.Workspace, id string) ([]plannedFile, string, error) {
	files, err := s.Store.ListChangesetFiles(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dir, err := s.stagingDir(id)
	if err != nil {
		return nil, "", err
	}
	root, err := policy.Open(ws.RootPath)
	if err != nil {
		return nil, "", errors.New("workspace unavailable")
	}
	planned := make([]plannedFile, 0, len(files))
	var diff strings.Builder
	for _, file := range files {
		content, err := readStaged(dir, file.Path)
		if err != nil {
			return nil, "", err
		}
		if sha256Hex(content) != strings.ToLower(file.StagedSHA256) || int64(len(content)) != file.SizeBytes {
			return nil, "", errors.New("staged file does not match its record")
		}
		item := plannedFile{rel: file.Path, operation: file.Operation, base: file.BaseSHA256, content: content}
		var original []byte
		if file.Operation == "replace" {
			original, _, err = visibleOriginal(root, ws, file.Path)
			if err != nil {
				return nil, "", err
			}
		}
		diff.WriteString(unified(file.Path, original, content))
		planned = append(planned, item)
	}
	return planned, diff.String(), nil
}

func (s *Stager) recheck(ws store.Workspace, file plannedFile) error {
	_, err := s.inspect(ws, File{
		Path:       file.rel,
		Operation:  file.operation,
		BaseSHA256: file.base,
		Content:    file.content,
	}, true)
	return err
}

type installed struct {
	dest   string
	backup string
	dirs   []string
}

func install(root *policy.Root, file plannedFile) (installed, error) {
	dest, err := lexicalPath(root, file.rel)
	if err != nil {
		return installed{}, err
	}
	dirs, err := ensureParents(root, file.rel)
	if err != nil {
		removeDirs(dirs)
		return installed{}, err
	}
	backup, err := placeFile(filepath.Dir(dest), dest, file.content, file.operation == "replace")
	if err != nil {
		removeDirs(dirs)
		return installed{}, annotatePath(err, file.rel)
	}
	return installed{dest: dest, backup: backup, dirs: dirs}, nil
}

func (s *Stager) undo(ctx context.Context, cs store.Changeset, done []installed, results []FileResult, failed int, cause error) error {
	restoreErr := restoreAll(done)
	status := "rolled_back"
	rolledBack := true
	if restoreErr != nil {
		status = "inconsistent"
		rolledBack = false
		_ = s.Store.UpdateChangesetStatus(ctx, cs.ID, cs.WorkspaceID, "inconsistent", "restore failed", "", s.now())
	}
	files := append([]FileResult(nil), results...)
	if failed >= 0 && failed < len(files) {
		name, hash := failureStatus(cause)
		files[failed] = FileResult{Path: files[failed].Path, Status: name, CurrentSHA256: hash}
	}
	for i := range done {
		if i >= len(files) || files[i].Status != "applied" {
			continue
		}
		if restoreErr != nil {
			files[i].Status = "restore_failed"
			continue
		}
		files[i].Status = "rolled_back"
		files[i].ResultSHA256 = ""
	}
	s.recordAudit(ctx, cs.WorkspaceID, cs.CapabilityID, "rollback")
	return &Rollback{RolledBack: rolledBack, Status: status, Files: files, Cause: cause}
}

func failureStatus(err error) (string, string) {
	var conflict *Conflict
	if errors.As(err, &conflict) {
		return "conflict", conflict.CurrentSHA256
	}
	if errors.Is(err, ErrHidden) {
		return "not_found", ""
	}
	var rej *Rejection
	if errors.As(err, &rej) {
		if rej.Code == "" {
			return "rejected", ""
		}
		return rej.Code, ""
	}
	return "failed", ""
}

func restoreAll(done []installed) error {
	if applyHook.restoreFailed() {
		return errors.New("restore failed")
	}
	var first error
	for i := len(done) - 1; i >= 0; i-- {
		if err := restoreOne(done[i]); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func restoreOne(item installed) error {
	if item.dest != "" {
		if err := os.Remove(item.dest); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if item.backup != "" {
		if err := os.Rename(item.backup, item.dest); err != nil {
			return err
		}
	}
	if item.dest != "" {
		if err := fsyncDir(filepath.Dir(item.dest)); err != nil {
			return err
		}
	}
	removeDirs(item.dirs)
	return nil
}

func discardBackups(done []installed) error {
	for _, item := range done {
		if item.backup == "" {
			continue
		}
		if err := os.Remove(item.backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := fsyncDir(filepath.Dir(item.backup)); err != nil {
			return err
		}
	}
	return nil
}

func lexicalPath(root *policy.Root, rel string) (string, error) {
	cleaned, err := policy.Clean(rel)
	if err != nil || unsafePath(cleaned) || cleaned != rel {
		return "", &Rejection{Code: "clean", Path: rel}
	}
	current := root.Path()
	parts := strings.Split(rel, "/")
	for i, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		next := filepath.Join(current, seg)
		if !contained(root.Path(), next) {
			return "", &Rejection{Code: "symlink", Path: rel}
		}
		info, lerr := os.Lstat(next)
		last := i == len(parts)-1
		if errors.Is(lerr, os.ErrNotExist) {
			full := filepath.Join(current, filepath.FromSlash(strings.Join(parts[i:], "/")))
			if !contained(root.Path(), full) {
				return "", &Rejection{Code: "symlink", Path: rel}
			}
			return full, nil
		}
		if lerr != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", &Rejection{Code: "symlink", Path: rel}
		}
		if last {
			if !info.Mode().IsRegular() {
				return "", &Rejection{Code: "symlink", Path: rel}
			}
			return next, nil
		}
		if !info.IsDir() {
			return "", &Rejection{Code: "exists", Path: rel}
		}
		current = next
	}
	return "", &Rejection{Code: "clean", Path: rel}
}

func ensureParents(root *policy.Root, rel string) ([]string, error) {
	parent := path.Dir(rel)
	if parent == "." || parent == "" {
		return nil, nil
	}
	var created []string
	current := root.Path()
	for _, seg := range strings.Split(parent, "/") {
		if seg == "" || seg == "." {
			continue
		}
		next := filepath.Join(current, seg)
		if !contained(root.Path(), next) {
			return created, &Rejection{Code: "symlink", Path: rel}
		}
		info, lerr := os.Lstat(next)
		if errors.Is(lerr, os.ErrNotExist) {
			if err := os.Mkdir(next, 0o755); err != nil {
				return created, err
			}
			if err := os.Chmod(next, 0o755); err != nil {
				return created, err
			}
			if err := fsyncDir(current); err != nil {
				return created, err
			}
			created = append(created, next)
			current = next
			continue
		}
		if lerr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return created, &Rejection{Code: "symlink", Path: rel}
		}
		current = next
	}
	return created, nil
}

func removeDirs(dirs []string) {
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil {
			return
		}
		_ = fsyncDir(filepath.Dir(dirs[i]))
	}
}

func placeFile(dir, dest string, data []byte, replace bool) (string, error) {
	info, lerr := os.Lstat(dest)
	exists := lerr == nil
	if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return "", errors.New("write file")
	}
	if exists {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", &Rejection{Code: "symlink"}
		}
		if !replace {
			return "", &Rejection{Code: "exists"}
		}
	} else if replace {
		return "", &Rejection{Code: "missing"}
	}
	mode := os.FileMode(0o644)
	if exists && replace {
		mode = info.Mode() & 0o777
	}
	tmp, err := uniqueName(dir, ".contextport-part-")
	if err != nil {
		return "", err
	}
	if err := writeTemp(tmp, data, mode); err != nil {
		return "", errors.New("write file")
	}
	backup := ""
	if replace {
		backup, err = uniqueName(dir, ".contextport-backup-")
		if err != nil {
			_ = os.Remove(tmp)
			return "", err
		}
		if err := os.Rename(dest, backup); err != nil {
			_ = os.Remove(tmp)
			return "", errors.New("write file")
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		if backup != "" {
			_ = os.Rename(backup, dest)
			_ = fsyncDir(dir)
		}
		return "", errors.New("write file")
	}
	if err := fsyncDir(dir); err != nil {
		_ = os.Remove(dest)
		if backup != "" {
			_ = os.Rename(backup, dest)
		}
		_ = fsyncDir(dir)
		return "", errors.New("write file")
	}
	return backup, nil
}

func writeTemp(path string, data []byte, mode os.FileMode) error {
	fd, err := unix.Open(path, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644)
	if err != nil {
		return err
	}
	if err := unix.Fchmod(fd, uint32(mode&0o777)); err != nil {
		_ = unix.Close(fd)
		_ = os.Remove(path)
		return err
	}
	f := os.NewFile(uintptr(fd), filepath.Base(path))
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	if err := writeAll(f, data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

func writeAll(f *os.File, data []byte) error {
	for len(data) > 0 {
		n, err := f.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("short write")
		}
		data = data[n:]
	}
	return nil
}

func fsyncDir(dir string) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	syncErr := unix.Fsync(fd)
	closeErr := unix.Close(fd)
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func uniqueName(dir, prefix string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	name := filepath.Join(dir, prefix+hex.EncodeToString(buf[:]))
	if !contained(dir, name) {
		return "", errors.New("write file")
	}
	return name, nil
}

func annotatePath(err error, rel string) error {
	var rej *Rejection
	if errors.As(err, &rej) && rej.Path == "" {
		rej.Path = rel
	}
	return err
}
