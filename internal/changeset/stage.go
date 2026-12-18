// Package changeset stages full-file creates and replaces outside the work tree.
// Diffs are computed in process. This package does not run git.
package changeset

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/store"
)

const (
	defaultTTL = 24 * time.Hour
	maxTTL     = 7 * 24 * time.Hour
	// MaxProposalFiles is the most files one proposal payload may contain.
	MaxProposalFiles = 20
	// loadCap bounds how much of an existing file is held for a diff.
	loadCap = 32 << 20
)

// ErrInvalid is a malformed change-set request.
var ErrInvalid = errors.New("invalid changeset request")

// ErrHidden means the existing file is not readable. Callers must not return
// its bytes or its hash. The HTTP layer answers 404 with a fixed error string.
var ErrHidden = errors.New("not found")

// Stager stores change-set bytes under DataDir and metadata in Store.
type Stager struct {
	Store                  *store.Store
	DataDir                string
	Now                    func() time.Time
	AllowVCSMetadataWrites bool
	// ActorID, when set, confines staging and apply to that capability's change sets.
	ActorID string
}

// File is one staged create or replace.
type File struct {
	Path       string
	Operation  string
	BaseSHA256 string
	Content    []byte
}

// Rejection is a policy or content failure. Path is workspace-relative.
type Rejection struct {
	Code string
	Path string
}

func (e *Rejection) Error() string {
	if e == nil {
		return "rejected"
	}
	if e.Path == "" {
		return e.Code
	}
	return e.Code + ": " + e.Path
}

// Conflict is a replace whose base_sha256 is not the current file hash.
// Nothing in the work tree was written.
type Conflict struct {
	Path          string
	CurrentSHA256 string
}

func (e *Conflict) Error() string {
	if e == nil {
		return "conflict"
	}
	if e.Path == "" {
		return "conflict"
	}
	return "conflict: " + e.Path
}

// Create opens a change set and its staging directory, mode 0700.
func (s *Stager) Create(ctx context.Context, workspaceID, capabilityID string, ttl time.Duration) (store.Changeset, error) {
	if s == nil || s.Store == nil || s.DataDir == "" {
		return store.Changeset{}, errors.New("changeset stager is not configured")
	}
	if ttl <= 0 || ttl > maxTTL {
		return store.Changeset{}, ErrInvalid
	}
	now := s.now()
	cs, err := s.Store.CreateChangeset(ctx, workspaceID, capabilityID, now.Add(ttl), now)
	if err != nil {
		return store.Changeset{}, err
	}
	dir, err := s.stagingDir(cs.ID)
	if err != nil {
		_ = s.Store.DeleteChangeset(ctx, cs.ID, workspaceID)
		return store.Changeset{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		_ = s.Store.DeleteChangeset(ctx, cs.ID, workspaceID)
		return store.Changeset{}, errors.New("create staging directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		_ = s.Store.DeleteChangeset(ctx, cs.ID, workspaceID)
		return store.Changeset{}, errors.New("create staging directory")
	}
	return cs, nil
}

// Stage writes one file under the staging directory. The work tree is not modified.
// A repeated path replaces the staged copy. Hash mismatches are left for Validate.
func (s *Stager) Stage(ctx context.Context, ws store.Workspace, id string, file File) error {
	unlock := lockWorkspace(ws.ID)
	defer unlock()
	return s.stageUnlocked(ctx, ws, id, file)
}

func (s *Stager) stageUnlocked(ctx context.Context, ws store.Workspace, id string, file File) error {
	cs, err := s.changeset(ctx, ws.ID, id)
	if err != nil {
		return err
	}
	if cs.Sealed {
		return ErrInvalid
	}
	if rejectedClientPath(file.Path) {
		return &Rejection{Code: "clean"}
	}
	if err := s.rejectPrefix(ctx, cs.CapabilityID, file.Path); err != nil {
		return err
	}
	checked, err := s.inspect(ws, file, false)
	if err != nil {
		return err
	}
	dir, err := s.stagingDir(cs.ID)
	if err != nil {
		return err
	}
	dest, err := stagedPath(dir, checked.rel)
	if err != nil {
		return &Rejection{Code: "clean", Path: checked.rel}
	}
	if err := writeStaged(dest, file.Content); err != nil {
		return errors.New("write staged file")
	}
	sum := sha256Hex(file.Content)
	base := ""
	if file.Operation == "replace" {
		base = checked.base
	}
	if err := s.Store.UpsertChangesetFile(ctx, cs.ID, checked.rel, file.Operation, base, sum, int64(len(file.Content))); err != nil {
		return err
	}
	if cs.Status != "open" {
		if err := s.Store.UpdateChangesetStatus(ctx, cs.ID, ws.ID, "open", "", "", s.now()); err != nil {
			return err
		}
	}
	return nil
}

// Validate rechecks every staged file. A replace whose base_sha256 does not
// match the current bytes returns *Conflict and does not write the work tree.
func (s *Stager) Validate(ctx context.Context, ws store.Workspace, id string) error {
	unlock := lockWorkspace(ws.ID)
	defer unlock()
	return s.validateUnlocked(ctx, ws, id)
}

func (s *Stager) validateUnlocked(ctx context.Context, ws store.Workspace, id string) error {
	cs, err := s.changeset(ctx, ws.ID, id)
	if err != nil {
		return err
	}
	files, err := s.Store.ListChangesetFiles(ctx, cs.ID)
	if err != nil {
		return err
	}
	dir, err := s.stagingDir(cs.ID)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := s.rejectPrefix(ctx, cs.CapabilityID, file.Path); err != nil {
			return err
		}
		content, err := readStaged(dir, file.Path)
		if err != nil {
			return err
		}
		if sha256Hex(content) != strings.ToLower(file.StagedSHA256) || int64(len(content)) != file.SizeBytes {
			return errors.New("staged file does not match its record")
		}
		if _, err := s.inspect(ws, File{
			Path:       file.Path,
			Operation:  file.Operation,
			BaseSHA256: file.BaseSHA256,
			Content:    content,
		}, true); err != nil {
			return err
		}
	}
	return s.Store.UpdateChangesetStatus(ctx, cs.ID, ws.ID, "validated", "", "", s.now())
}

// Diff returns a unified diff of the current bytes and the staged bytes.
func (s *Stager) Diff(ctx context.Context, ws store.Workspace, id string) (string, error) {
	if _, err := s.changeset(ctx, ws.ID, id); err != nil {
		return "", err
	}
	files, err := s.Store.ListChangesetFiles(ctx, id)
	if err != nil {
		return "", err
	}
	dir, err := s.stagingDir(id)
	if err != nil {
		return "", err
	}
	root, err := policy.Open(ws.RootPath)
	if err != nil {
		return "", errors.New("workspace unavailable")
	}
	var b strings.Builder
	for _, file := range files {
		rel, err := policy.Clean(file.Path)
		if err != nil || rel != file.Path {
			return "", &Rejection{Code: "clean"}
		}
		staged, err := readStaged(dir, rel)
		if err != nil {
			return "", err
		}
		var original []byte
		if file.Operation == "replace" {
			original, _, err = visibleOriginal(root, ws, rel)
			if err != nil {
				return "", err
			}
		}
		b.WriteString(unified(rel, original, staged))
	}
	return b.String(), nil
}

// Delete removes the change-set row and its staging directory.
func (s *Stager) Delete(ctx context.Context, workspaceID, id string) error {
	unlock := lockWorkspace(workspaceID)
	defer unlock()
	return s.deleteUnlocked(ctx, workspaceID, id)
}

func (s *Stager) deleteUnlocked(ctx context.Context, workspaceID, id string) error {
	if _, err := s.changeset(ctx, workspaceID, id); err != nil {
		return err
	}
	dir, err := s.stagingDir(id)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteChangeset(ctx, id, workspaceID); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return errors.New("remove staging directory")
	}
	return nil
}

func (s *Stager) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Stager) changeset(ctx context.Context, workspaceID, id string) (store.Changeset, error) {
	if s == nil || s.Store == nil {
		return store.Changeset{}, errors.New("changeset stager is not configured")
	}
	if !validID(id) {
		return store.Changeset{}, store.ErrNotFound
	}
	cs, err := s.Store.GetChangeset(ctx, id, workspaceID)
	if err != nil {
		return store.Changeset{}, err
	}
	if !cs.ExpiresAt.After(s.now()) {
		return store.Changeset{}, store.ErrNotFound
	}
	if s.ActorID != "" && cs.CapabilityID != s.ActorID {
		return store.Changeset{}, store.ErrNotFound
	}
	return cs, nil
}

func (s *Stager) stagingDir(id string) (string, error) {
	if !validID(id) || s.DataDir == "" {
		return "", store.ErrNotFound
	}
	parent := filepath.Join(s.DataDir, "staging")
	dir := filepath.Join(parent, id)
	rel, err := filepath.Rel(parent, dir)
	if err != nil || rel != id {
		return "", store.ErrNotFound
	}
	return dir, nil
}

type inspected struct {
	rel  string
	base string
}

// inspect runs Clean, Decide, symlink resolution with followFinal false,
// UTF-8, size, and high-severity content scanning. checkHash compares a
// replace base_sha256 with the current bytes.
func (s *Stager) inspect(ws store.Workspace, file File, checkHash bool) (inspected, error) {
	if rejectedClientPath(file.Path) {
		return inspected{}, &Rejection{Code: "clean"}
	}
	if file.Operation != "create" && file.Operation != "replace" {
		return inspected{}, ErrInvalid
	}
	rel, err := policy.Clean(file.Path)
	if err != nil || unsafePath(rel) {
		return inspected{}, &Rejection{Code: "clean"}
	}
	if err := rejectVCSMetadata(rel, s.AllowVCSMetadataWrites); err != nil {
		return inspected{}, err
	}
	base := ""
	if file.Operation == "replace" {
		if !validSHA256(file.BaseSHA256) {
			return inspected{}, ErrInvalid
		}
		base = strings.ToLower(file.BaseSHA256)
	}
	if rejectedText(file.Content) {
		return inspected{}, &Rejection{Code: "utf8", Path: rel}
	}
	root, err := policy.Open(ws.RootPath)
	if err != nil {
		return inspected{}, errors.New("workspace unavailable")
	}
	if symlinkAncestor(root, rel) {
		return inspected{}, &Rejection{Code: "symlink", Path: rel}
	}
	ignored, err := gitIgnored(root, rel, ws.HonorGitignore, ws.MaxFileBytes)
	if err != nil {
		return inspected{}, errors.New("workspace unavailable")
	}
	operator, err := filter.NewPolicy(ws.Allow, ws.Deny)
	if err != nil {
		return inspected{}, errors.New("workspace unavailable")
	}
	if err := policy.Decide(policy.Input{
		Rel:        rel,
		Size:       int64(len(file.Content)),
		Gitignored: ignored,
	}, policy.Options{
		HonorGitignore: ws.HonorGitignore,
		MaxFileBytes:   ws.MaxFileBytes,
		Operator:       operator,
	}); err != nil {
		return inspected{}, &Rejection{Code: policyCode(err), Path: rel}
	}
	if highSeverity(rel, file.Content) {
		return inspected{}, &Rejection{Code: "secretscan", Path: rel}
	}
	exists, _, err := currentState(root, rel)
	if err != nil {
		var rej *Rejection
		if errors.As(err, &rej) {
			if rej.Path == "" {
				rej.Path = rel
			}
			return inspected{}, rej
		}
		return inspected{}, &Rejection{Code: "symlink", Path: rel}
	}
	if file.Operation == "create" && exists {
		return inspected{}, &Rejection{Code: "exists", Path: rel}
	}
	if file.Operation == "replace" && !exists {
		return inspected{}, &Rejection{Code: "missing", Path: rel}
	}
	if checkHash && file.Operation == "replace" {
		_, sum, err := visibleOriginal(root, ws, rel)
		if err != nil {
			return inspected{}, err
		}
		if sum != base {
			return inspected{}, &Conflict{Path: rel, CurrentSHA256: sum}
		}
	}
	return inspected{rel: rel, base: base}, nil
}

func rejectVCSMetadata(rel string, allow bool) error {
	if policy.MandatoryDeny(rel) {
		return &Rejection{Code: "mandatory-deny", Path: rel}
	}
	base := path.Base(rel)
	if !allow && (strings.EqualFold(base, ".gitignore") || strings.EqualFold(base, ".gitattributes")) {
		return &Rejection{Code: "vcs-metadata", Path: rel}
	}
	return nil
}

func policyCode(err error) string {
	switch {
	case errors.Is(err, policy.ErrMandatory):
		return "mandatory-deny"
	case errors.Is(err, policy.ErrGitignore):
		return "gitignore"
	case errors.Is(err, policy.ErrOperator):
		return "operator"
	case errors.Is(err, policy.ErrBinary):
		return "binary"
	case errors.Is(err, policy.ErrOversize):
		return "size"
	default:
		return "clean"
	}
}

func highSeverity(rel string, content []byte) bool {
	limit := len(content)
	if limit < 1 {
		limit = 1
	}
	scanner := secretscan.New(secretscan.Options{ScanContent: true, MaxContentBytes: limit})
	for _, finding := range scanner.ScanContent(rel, content) {
		if finding.Severity == secretscan.SeverityHigh {
			return true
		}
	}
	return false
}

func rejectedText(content []byte) bool {
	return bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content)
}

// symlinkAncestor rejects a write whose parent is reached through a symlink.
// The final path element is checked separately so a missing file can still be created.
func symlinkAncestor(root *policy.Root, rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return false
	}
	current := root.Path()
	for _, elem := range parts[:len(parts)-1] {
		if elem == "" || elem == "." {
			continue
		}
		next := filepath.Join(current, elem)
		info, err := os.Lstat(next)
		if err != nil {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
		if !info.IsDir() {
			return true
		}
		current = next
	}
	return false
}

func unsafePath(rel string) bool {
	for _, r := range rel {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func gitIgnored(root *policy.Root, rel string, honor bool, max int64) (bool, error) {
	if !honor {
		return false, nil
	}
	var rules []policy.Rule
	for _, dir := range ignoreDirs(rel) {
		name := ".gitignore"
		if dir != "" {
			name = dir + "/.gitignore"
		}
		if policy.MandatoryDeny(name) {
			continue
		}
		data, err := readOptional(root, name, max)
		if err != nil {
			return false, err
		}
		if data == nil {
			continue
		}
		rules = append(rules, policy.ParseGitignore(dir, string(data))...)
	}
	return policy.Ignored(rules, rel, false), nil
}

func ignoreDirs(rel string) []string {
	dirs := []string{""}
	parent := path.Dir(rel)
	if parent == "." || parent == "/" {
		return dirs
	}
	acc := ""
	for _, seg := range strings.Split(parent, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if acc == "" {
			acc = seg
		} else {
			acc += "/" + seg
		}
		dirs = append(dirs, acc)
	}
	return dirs
}

func readOptional(root *policy.Root, rel string, max int64) ([]byte, error) {
	abs, err := root.Resolve(rel, true)
	if err != nil {
		if errors.Is(err, policy.ErrPath) {
			return nil, nil
		}
		return nil, err
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	if max > 0 && info.Size() > max {
		return nil, nil
	}
	return readNoFollow(abs, max)
}

// currentState resolves rel with followFinal false. A final symlink is rejected.
// A missing file is exists == false.
func currentState(root *policy.Root, rel string) (bool, string, error) {
	abs, err := root.Resolve(rel, false)
	if err != nil {
		if missingInside(root, rel) {
			return false, "", nil
		}
		return false, "", &Rejection{Code: "symlink", Path: rel}
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", &Rejection{Code: "symlink", Path: rel}
	}
	if info.IsDir() {
		return false, "", &Rejection{Code: "exists", Path: rel}
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false, "", &Rejection{Code: "symlink", Path: rel}
	}
	sum, err := hashNoFollow(abs)
	if err != nil {
		return false, "", err
	}
	return true, sum, nil
}

// visibleOriginal returns the existing file only when Clean, Decide, UTF-8,
// and a high-severity content scan would let the reader show it.
// A rejected file returns ErrHidden and no hash.
func visibleOriginal(root *policy.Root, ws store.Workspace, rel string) ([]byte, string, error) {
	cleaned, err := policy.Clean(rel)
	if err != nil || unsafePath(cleaned) || cleaned != rel {
		return nil, "", ErrHidden
	}
	abs, err := root.Resolve(rel, false)
	if err != nil {
		if missingInside(root, rel) {
			return nil, "", &Rejection{Code: "missing", Path: rel}
		}
		return nil, "", &Rejection{Code: "symlink", Path: rel}
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", &Rejection{Code: "missing", Path: rel}
	}
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, "", &Rejection{Code: "symlink", Path: rel}
	}
	ignored, err := gitIgnored(root, rel, ws.HonorGitignore, ws.MaxFileBytes)
	if err != nil {
		return nil, "", errors.New("workspace unavailable")
	}
	operator, err := filter.NewPolicy(ws.Allow, ws.Deny)
	if err != nil {
		return nil, "", errors.New("workspace unavailable")
	}
	if err := policy.Decide(policy.Input{
		Rel:        rel,
		Size:       info.Size(),
		Gitignored: ignored,
	}, policy.Options{
		HonorGitignore: ws.HonorGitignore,
		MaxFileBytes:   ws.MaxFileBytes,
		Operator:       operator,
	}); err != nil {
		return nil, "", ErrHidden
	}
	data, err := readNoFollow(abs, loadLimit(ws.MaxFileBytes))
	if err != nil || rejectedText(data) || highSeverity(rel, data) {
		return nil, "", ErrHidden
	}
	return data, sha256Hex(data), nil
}

func missingInside(root *policy.Root, rel string) bool {
	current := root.Path()
	parts := strings.Split(rel, "/")
	for i, elem := range parts {
		if elem == "" || elem == "." {
			continue
		}
		next := filepath.Join(current, elem)
		if !contained(root.Path(), next) {
			return false
		}
		info, err := os.Lstat(next)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if i != len(parts)-1 && !info.IsDir() {
			return false
		}
		current = next
	}
	return false
}

func contained(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func readNoFollow(abs string, max int64) ([]byte, error) {
	fd, err := unix.Open(abs, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), filepath.Base(abs))
	defer func() { _ = f.Close() }()
	limit := max
	if limit < 0 {
		limit = 0
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, policy.ErrOversize
	}
	return data, nil
}

func hashNoFollow(abs string) (string, error) {
	fd, err := unix.Open(abs, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ELOOP) {
		return "", policy.ErrPath
	}
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), filepath.Base(abs))
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func loadLimit(max int64) int64 {
	if max <= 0 || max > loadCap {
		return loadCap
	}
	return max
}

func readStaged(dir, rel string) ([]byte, error) {
	dest, err := stagedPath(dir, rel)
	if err != nil {
		return nil, errors.New("staged file is missing")
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		return nil, errors.New("staged file is missing")
	}
	return data, nil
}

func stagedPath(dir, rel string) (string, error) {
	cleaned, err := policy.Clean(rel)
	if err != nil || unsafePath(cleaned) {
		return "", policy.ErrPath
	}
	full := filepath.Join(dir, filepath.FromSlash(cleaned))
	back, err := filepath.Rel(dir, full)
	if err != nil {
		return "", policy.ErrPath
	}
	if back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", policy.ErrPath
	}
	return full, nil
}

func writeStaged(dest string, data []byte) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".part-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	ok = true
	return nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func unified(rel string, oldContent, newContent []byte) string {
	ops := diffOps(splitLines(oldContent), splitLines(newContent))
	return formatUnified(rel, ops)
}

func splitLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	text := strings.TrimSuffix(string(content), "\n")
	return strings.Split(text, "\n")
}

type diffEdit struct {
	kind byte
	text string
}

func diffOps(oldLines, newLines []string) []diffEdit {
	n, m := len(oldLines), len(newLines)
	if n > 0 && m > 0 && n*m > 250000 {
		ops := make([]diffEdit, 0, n+m)
		for _, line := range oldLines {
			ops = append(ops, diffEdit{kind: '-', text: line})
		}
		for _, line := range newLines {
			ops = append(ops, diffEdit{kind: '+', text: line})
		}
		return ops
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := make([]diffEdit, 0, n+m)
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && oldLines[i] == newLines[j]:
			ops = append(ops, diffEdit{kind: ' ', text: oldLines[i]})
			i++
			j++
		case i < n && (j == m || dp[i+1][j] >= dp[i][j+1]):
			ops = append(ops, diffEdit{kind: '-', text: oldLines[i]})
			i++
		default:
			ops = append(ops, diffEdit{kind: '+', text: newLines[j]})
			j++
		}
	}
	return ops
}

func formatUnified(rel string, ops []diffEdit) string {
	const ctx = 3
	var changes []int
	for i, op := range ops {
		if op.kind != ' ' {
			changes = append(changes, i)
		}
	}
	if len(changes) == 0 {
		return ""
	}
	var ranges [][2]int
	for _, i := range changes {
		lo := max(i-ctx, 0)
		hi := i + ctx + 1
		if hi > len(ops) {
			hi = len(ops)
		}
		if len(ranges) == 0 || lo > ranges[len(ranges)-1][1] {
			ranges = append(ranges, [2]int{lo, hi})
			continue
		}
		ranges[len(ranges)-1][1] = hi
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", rel, rel, rel, rel)
	oldLine, newLine := 1, 1
	cursor := 0
	for _, rg := range ranges {
		for cursor < rg[0] {
			advance(&oldLine, &newLine, ops[cursor].kind)
			cursor++
		}
		oldStart, newStart := oldLine, newLine
		oldCount, newCount := 0, 0
		var body strings.Builder
		for cursor < rg[1] {
			op := ops[cursor]
			fmt.Fprintf(&body, "%c%s\n", op.kind, op.text)
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
			advance(&oldLine, &newLine, op.kind)
			cursor++
		}
		if oldCount == 0 {
			oldStart = 0
		}
		if newCount == 0 {
			newStart = 0
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n%s", oldStart, oldCount, newStart, newCount, body.String())
	}
	return b.String()
}

func advance(oldLine, newLine *int, kind byte) {
	if kind != '+' {
		*oldLine++
	}
	if kind != '-' {
		*newLine++
	}
}

// DefaultTTL is the life of a change set when the request omits ttl_seconds.
func DefaultTTL() time.Duration { return defaultTTL }

// MaxTTL is the longest accepted ttl_seconds interval.
func MaxTTL() time.Duration { return maxTTL }
