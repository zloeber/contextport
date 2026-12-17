package changeset

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/store"
)

func TestApplyRollbackRestoresTheFirstFile(t *testing.T) {
	fx := newStageFixture(t)
	resetApplyHooks(t)
	cs := fx.open(t, time.Hour)
	originalReadme := readRepoFile(t, fx.root, "README.md")
	originalNotes := readRepoFile(t, fx.root, "notes/a.go")
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	stageReplace(t, fx, cs.ID, "notes/a.go", "package notes\nfunc Applied() {}\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	approveChangeset(t, fx, cs.ID)

	applyHook.setAfterRename(func(rel string) {
		if rel != "README.md" {
			return
		}
		writeRepoFile(t, filepath.Join(fx.root, "notes", "a.go"), "changed\n")
	})

	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "propose")
	var rolled *Rollback
	if !errors.As(err, &rolled) {
		t.Fatalf("apply err = %v", err)
	}
	if !rolled.RolledBack || rolled.Status != "rolled_back" {
		t.Fatalf("rollback = %+v", rolled)
	}
	if strings.Contains(rolled.Error(), fx.root) || strings.Contains(rolled.Error(), "changed") {
		t.Fatalf("rollback error leaks the root or the file bytes: %s", rolled.Error())
	}
	status := map[string]FileResult{}
	for _, file := range rolled.Files {
		status[file.Path] = file
		if strings.Contains(file.Path, fx.root) || filepath.IsAbs(file.Path) {
			t.Fatalf("path %q is not workspace-relative", file.Path)
		}
	}
	if status["README.md"].Status != "rolled_back" {
		t.Fatalf("README status = %+v", status["README.md"])
	}
	notes := status["notes/a.go"]
	if notes.Status != "conflict" || notes.CurrentSHA256 != sumHex([]byte("changed\n")) {
		t.Fatalf("notes status = %+v", notes)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), originalReadme) {
		t.Fatalf("README.md was not restored")
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "notes/a.go"), []byte("changed\n")) {
		t.Fatalf("notes/a.go = %q", readRepoFile(t, fx.root, "notes/a.go"))
	}
	if !bytesEqual(t, originalNotes, []byte("package notes\n")) {
		t.Fatalf("fixture notes changed before the test")
	}
	assertApplyAudit(t, fx, "rollback")
	assertNoApplyDebris(t, fx.root)
}

func TestApplyHashMismatchWritesNothing(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	stageReplace(t, fx, cs.ID, "notes/a.go", "package notes\nfunc Later() {}\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	approveChangeset(t, fx, cs.ID)
	writeRepoFile(t, filepath.Join(fx.root, "README.md"), "mutated\n")
	notes := readRepoFile(t, fx.root, "notes/a.go")

	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "propose")
	var conflict *Conflict
	if !errors.As(err, &conflict) {
		t.Fatalf("apply err = %v", err)
	}
	if conflict.Path != "README.md" || conflict.CurrentSHA256 != sumHex([]byte("mutated\n")) {
		t.Fatalf("conflict = %+v", conflict)
	}
	var rolled *Rollback
	if errors.As(err, &rolled) {
		t.Fatalf("mismatch before the first rename rolled back: %+v", rolled)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), []byte("mutated\n")) {
		t.Fatalf("README.md changed")
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "notes/a.go"), notes) {
		t.Fatalf("notes/a.go changed")
	}
	if _, statErr := os.Stat(filepath.Join(fx.data, "staging", cs.ID)); statErr != nil {
		t.Fatalf("staging dir missing after a conflict: %v", statErr)
	}
	assertNoApplyDebris(t, fx.root)
}

func TestApplyProposeWithoutApproval(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, "README.md")
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "propose")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("apply err = %v", err)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("unapproved apply wrote README.md")
	}
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.ApprovedAt != nil || loaded.Status == "applied" {
		t.Fatalf("changeset = %+v", loaded)
	}
}

func TestApplyScopeFromValidated(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if _, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply"); !errors.Is(err, ErrNotValidated) {
		t.Fatalf("unvalidated apply err = %v", err)
	}
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "validated" || loaded.ApprovedAt != nil {
		t.Fatalf("changeset = %+v", loaded)
	}

	result, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Status != "applied" || result.RolledBack {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Diff, "README.md") || !strings.Contains(result.Diff, "\n-hello\n") || !strings.Contains(result.Diff, "\n+goodbye\n") {
		t.Fatalf("diff = %q", result.Diff)
	}
	if strings.Contains(result.Diff, fx.root) {
		t.Fatalf("diff contains the workspace root")
	}
	if len(result.Files) != 1 || result.Files[0].Path != "README.md" || result.Files[0].Status != "applied" || result.Files[0].ResultSHA256 != sumHex([]byte("goodbye\n")) {
		t.Fatalf("files = %+v", result.Files)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), []byte("goodbye\n")) {
		t.Fatalf("README.md = %q", readRepoFile(t, fx.root, "README.md"))
	}
	info, err := os.Lstat(filepath.Join(fx.root, "README.md"))
	if err != nil {
		t.Fatalf("lstat README.md: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o644 {
		t.Fatalf("README.md mode = %o", info.Mode())
	}
	files, err := fx.st.ListChangesetFiles(t.Context(), cs.ID)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(files) != 1 || files[0].ResultSHA256 != sumHex([]byte("goodbye\n")) {
		t.Fatalf("persisted files = %+v", files)
	}
	applied, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get applied: %v", err)
	}
	if applied.Status != "applied" || applied.AppliedAt == nil {
		t.Fatalf("applied = %+v", applied)
	}
	if _, statErr := os.Stat(filepath.Join(fx.data, "staging", cs.ID)); !os.IsNotExist(statErr) {
		t.Fatalf("staging dir remains: %v", statErr)
	}
	assertApplyAudit(t, fx, "apply")
	assertNoApplyDebris(t, fx.root)
}

func TestApplyReplaceKeepsExecutableMode(t *testing.T) {
	fx := newStageFixture(t)
	readme := filepath.Join(fx.root, "README.md")
	if err := os.Chmod(readme, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if _, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	info, err := os.Lstat(readme)
	if err != nil {
		t.Fatalf("lstat: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&0o777 != 0o755 {
		t.Fatalf("README.md mode = %o", info.Mode())
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), []byte("goodbye\n")) {
		t.Fatalf("README.md = %q", readRepoFile(t, fx.root, "README.md"))
	}
}

func TestApplyConcurrentRenamesDoNotInterleave(t *testing.T) {
	fx := newStageFixture(t)
	resetApplyHooks(t)
	writeRepoFile(t, filepath.Join(fx.root, "alpha.txt"), "alpha\n")
	writeRepoFile(t, filepath.Join(fx.root, "beta.txt"), "beta\n")
	writeRepoFile(t, filepath.Join(fx.root, "gamma.txt"), "gamma\n")
	writeRepoFile(t, filepath.Join(fx.root, "delta.txt"), "delta\n")
	cs1 := stagePair(t, fx, "alpha.txt", "beta.txt", "ALPHA\n", "BETA\n")
	cs2 := stagePair(t, fx, "gamma.txt", "delta.txt", "GAMMA\n", "DELTA\n")

	var mu sync.Mutex
	var order []string
	applyHook.setAfterRename(func(rel string) {
		mu.Lock()
		order = append(order, rel)
		first := len(order) == 1
		mu.Unlock()
		if first {
			time.Sleep(200 * time.Millisecond)
		}
	})

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := fx.stager.Apply(t.Context(), fx.ws, cs1.ID, "apply")
		errs <- err
	}()
	go func() {
		defer wg.Done()
		_, err := fx.stager.Apply(t.Context(), fx.ws, cs2.ID, "apply")
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
	}
	if !renameGroups(order) {
		t.Fatalf("renames interleaved: %v", order)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "alpha.txt"), []byte("ALPHA\n")) || !bytesEqual(t, readRepoFile(t, fx.root, "beta.txt"), []byte("BETA\n")) {
		t.Fatalf("first pair was mixed")
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "gamma.txt"), []byte("GAMMA\n")) || !bytesEqual(t, readRepoFile(t, fx.root, "delta.txt"), []byte("DELTA\n")) {
		t.Fatalf("second pair was mixed")
	}
	assertNoApplyDebris(t, fx.root)
}

func TestApplyHiddenFileWritesNothing(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	secret := []byte("aws AKIAIOSFODNN7EXAMPLE\n")
	if err := os.WriteFile(filepath.Join(fx.root, "README.md"), secret, 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply")
	if !errors.Is(err, ErrHidden) {
		t.Fatalf("apply err = %v", err)
	}
	var conflict *Conflict
	if errors.As(err, &conflict) {
		t.Fatalf("hidden file returned a hash: %+v", conflict)
	}
	if strings.Contains(err.Error(), "AKIA") || strings.Contains(err.Error(), sumHex(secret)) || strings.Contains(err.Error(), fx.root) {
		t.Fatalf("error discloses the hidden file: %s", err.Error())
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), secret) {
		t.Fatalf("hidden file was written")
	}
}

func TestApplyCreateExistingPathWritesNothing(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	original := readRepoFile(t, fx.root, "README.md")
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:      "notes/new.txt",
		Operation: "create",
		Content:   []byte("created\n"),
	}); err != nil {
		t.Fatalf("stage create: %v", err)
	}
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	writeRepoFile(t, filepath.Join(fx.root, "notes", "new.txt"), "external\n")
	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply")
	var rej *Rejection
	if !errors.As(err, &rej) {
		t.Fatalf("apply err = %v", err)
	}
	if rej.Code != "exists" || rej.Path != "notes/new.txt" {
		t.Fatalf("rejection = %+v", rej)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("README.md was written")
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "notes/new.txt"), []byte("external\n")) {
		t.Fatalf("existing create target was overwritten")
	}
}

func TestApplyCreatesMissingParents(t *testing.T) {
	fx := newStageFixture(t)
	cs := fx.open(t, time.Hour)
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:      "nested/deep/note.txt",
		Operation: "create",
		Content:   []byte("note\n"),
	}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if _, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, filepath.Join("nested", "deep", "note.txt")), []byte("note\n")) {
		t.Fatalf("note.txt was not created")
	}
	for _, rel := range []string{"nested", filepath.Join("nested", "deep")} {
		info, err := os.Lstat(filepath.Join(fx.root, rel))
		if err != nil {
			t.Fatalf("lstat %s: %v", rel, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o755 {
			t.Fatalf("%s mode = %o", rel, info.Mode())
		}
	}
	info, err := os.Lstat(filepath.Join(fx.root, "nested", "deep", "note.txt"))
	if err != nil {
		t.Fatalf("lstat note: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o644 {
		t.Fatalf("note mode = %o", info.Mode())
	}
}

func TestApplyDoesNotWriteThroughASymlink(t *testing.T) {
	fx := newStageFixture(t)
	outside := t.TempDir()
	writeRepoFile(t, filepath.Join(outside, "victim.txt"), "safe\n")
	cs := fx.open(t, time.Hour)
	if err := fx.stager.Stage(t.Context(), fx.ws, cs.ID, File{
		Path:      "link/pwned.txt",
		Operation: "create",
		Content:   []byte("pwned\n"),
	}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(fx.root, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply")
	if err == nil {
		t.Fatal("apply wrote through a symlink")
	}
	if !bytesEqual(t, readRepoFile(t, outside, "victim.txt"), []byte("safe\n")) {
		t.Fatalf("symlink target was written")
	}
	if _, statErr := os.Stat(filepath.Join(outside, "pwned.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("pwned.txt exists outside the root: %v", statErr)
	}
}

func TestApplyFailedRestoreIsInconsistent(t *testing.T) {
	fx := newStageFixture(t)
	resetApplyHooks(t)
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	stageReplace(t, fx, cs.ID, "notes/a.go", "package notes\nfunc Applied() {}\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	applyHook.setAfterRename(func(rel string) {
		if rel != "README.md" {
			return
		}
		writeRepoFile(t, filepath.Join(fx.root, "notes", "a.go"), "changed\n")
		applyHook.setFailRestore(true)
	})
	_, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "apply")
	var rolled *Rollback
	if !errors.As(err, &rolled) {
		t.Fatalf("apply err = %v", err)
	}
	if rolled.RolledBack || rolled.Status != "inconsistent" {
		t.Fatalf("rollback = %+v", rolled)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), []byte("goodbye\n")) {
		t.Fatalf("README.md = %q", readRepoFile(t, fx.root, "README.md"))
	}
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "inconsistent" {
		t.Fatalf("status = %q", loaded.Status)
	}
}

func stageReplace(t *testing.T, fx stageFixture, id, rel, content string) {
	t.Helper()
	original := readRepoFile(t, fx.root, rel)
	if err := fx.stager.Stage(t.Context(), fx.ws, id, File{
		Path:       rel,
		Operation:  "replace",
		BaseSHA256: sumHex(original),
		Content:    []byte(content),
	}); err != nil {
		t.Fatalf("stage %s: %v", rel, err)
	}
}

func stagePair(t *testing.T, fx stageFixture, left, right, leftBody, rightBody string) store.Changeset {
	t.Helper()
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, left, leftBody)
	stageReplace(t, fx, cs.ID, right, rightBody)
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	return cs
}

func TestRestageClearsApprovalDigest(t *testing.T) {
	fx := newStageFixture(t)
	original := readRepoFile(t, fx.root, "README.md")
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	approveChangeset(t, fx, cs.ID)
	stageReplace(t, fx, cs.ID, "README.md", "other\n")
	loaded, err := fx.st.GetChangeset(t.Context(), cs.ID, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.Status != "open" || loaded.ApprovedAt != nil || loaded.ApprovalDigest != "" {
		t.Fatalf("restaged changeset = %+v", loaded)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("restage wrote README.md")
	}
}

func TestApplyProposeRejectsStagedBytesReplacedAfterApproval(t *testing.T) {
	fx := newStageFixture(t)
	original := readRepoFile(t, fx.root, "README.md")
	cs := fx.open(t, time.Hour)
	stageReplace(t, fx, cs.ID, "README.md", "goodbye\n")
	if err := fx.stager.Validate(t.Context(), fx.ws, cs.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	approveChangeset(t, fx, cs.ID)
	smuggled := []byte("smuggled\n")
	dir, err := fx.stager.stagingDir(cs.ID)
	if err != nil {
		t.Fatalf("staging dir: %v", err)
	}
	dest, err := stagedPath(dir, "README.md")
	if err != nil {
		t.Fatalf("staged path: %v", err)
	}
	if err := os.WriteFile(dest, smuggled, 0o600); err != nil {
		t.Fatalf("overwrite staged file: %v", err)
	}
	if err := fx.st.UpsertChangesetFile(t.Context(), cs.ID, "README.md", "replace", sumHex(original), sumHex(smuggled), int64(len(smuggled))); err != nil {
		t.Fatalf("update staged record: %v", err)
	}
	_, err = fx.stager.Apply(t.Context(), fx.ws, cs.ID, "propose")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("apply err = %v", err)
	}
	if !bytesEqual(t, readRepoFile(t, fx.root, "README.md"), original) {
		t.Fatalf("propose apply wrote README.md after the staged bytes changed")
	}
}

func TestStageAndApplyShareTheWorkspaceLock(t *testing.T) {
	fx := newStageFixture(t)
	resetApplyHooks(t)
	approved := "package notes\nfunc Applied() {}\n"
	cs := stagePair(t, fx, "README.md", "notes/a.go", "goodbye\n", approved)
	approveChangeset(t, fx, cs.ID)
	stageDone := make(chan error, 1)
	started := make(chan struct{})
	var once sync.Once
	applyHook.setAfterRename(func(rel string) {
		if rel != "README.md" {
			return
		}
		once.Do(func() {
			go func() {
				close(started)
				stageDone <- fx.stager.Stage(context.Background(), fx.ws, cs.ID, File{
					Path:       "notes/a.go",
					Operation:  "replace",
					BaseSHA256: sumHex([]byte("package notes\n")),
					Content:    []byte("package notes\nfunc Sneaked() {}\n"),
				})
			}()
			<-started
			select {
			case err := <-stageDone:
				t.Fatalf("stage finished while apply held the lock: %v", err)
			case <-time.After(200 * time.Millisecond):
			}
		})
	})
	if _, err := fx.stager.Apply(t.Context(), fx.ws, cs.ID, "propose"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	notes := readRepoFile(t, fx.root, "notes/a.go")
	if !bytesEqual(t, notes, []byte(approved)) || strings.Contains(string(notes), "Sneaked") {
		t.Fatalf("notes/a.go = %q", notes)
	}
	select {
	case err := <-stageDone:
		if err != nil {
			t.Fatalf("stage after apply: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("stage did not finish after apply released the lock")
	}
}

func assertApplyAudit(t *testing.T, fx stageFixture, action string) {
	t.Helper()
	events, err := fx.st.ListAudit(t.Context(), 10)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(events) != 1 || events[0].Action != action || events[0].WorkspaceID != fx.ws.ID || events[0].PublicationID != fx.cap.ID {
		t.Fatalf("audit = %+v", events)
	}
	if events[0].Path != "" || strings.Contains(events[0].Path, fx.root) || strings.Contains(events[0].RemoteAddr, "goodbye") {
		t.Fatalf("audit stored a path, root, or file bytes: %+v", events[0])
	}
}

func approveChangeset(t *testing.T, fx stageFixture, id string) {
	t.Helper()
	files, err := fx.st.ListChangesetFiles(t.Context(), id)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if _, err := fx.st.ApproveChangeset(t.Context(), id, store.DigestFiles(files), time.Now().UTC()); err != nil {
		t.Fatalf("approve: %v", err)
	}
	loaded, err := fx.st.GetChangeset(t.Context(), id, fx.ws.ID)
	if err != nil {
		t.Fatalf("get changeset: %v", err)
	}
	if loaded.ApprovedAt == nil || loaded.ApprovalDigest == "" {
		t.Fatalf("approved changeset = %+v", loaded)
	}
}

func renameGroups(order []string) bool {
	groups := [][2]string{{"alpha.txt", "beta.txt"}, {"delta.txt", "gamma.txt"}}
	if len(order) != 4 {
		return false
	}
	for i, group := range groups {
		if order[0] == group[0] && order[1] == group[1] {
			other := groups[1-i]
			return order[2] == other[0] && order[3] == other[1]
		}
	}
	return false
}

func assertNoApplyDebris(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".contextport-") {
			t.Fatalf("leftover apply file %s", name)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

func bytesEqual(t *testing.T, got, want []byte) bool {
	t.Helper()
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func resetApplyHooks(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		applyHook.setAfterRename(nil)
		applyHook.setFailRestore(false)
	})
}
