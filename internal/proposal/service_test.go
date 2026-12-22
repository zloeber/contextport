package proposal

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/changeset"
	"github.com/zloeber/contextport/internal/store"
)

// fixture wires a real store, a real git work tree, and a Service, the same
// way internal/server/proposals_api.go does for HTTP requests. The proposal
// package is the transport-independent core of the proposal gateway (ADR 0008),
// so its rules are tested here without going through the mux.
type fixture struct {
	root   string
	data   string
	st     *store.Store
	ws     store.Workspace
	svc    *Service
	now    time.Time
	caps   map[string]store.Capability
	stager *changeset.Stager
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := initRepo(t)
	data := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "contextport.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(t.Context(), "local-notes", root, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	fx := &fixture{root: root, data: data, st: st, ws: ws, now: now, caps: map[string]store.Capability{}}
	fx.stager = &changeset.Stager{Store: st, DataDir: data}
	fx.svc = &Service{Store: st, Stager: fx.stager, Now: func() time.Time { return now }}
	return fx
}

// endpoint mints a named capability the way the dashboard does.
func (f *fixture) endpoint(t *testing.T, name, permissions string, inspectAll bool) store.Capability {
	t.Helper()
	stored, scope, err := store.NormalizePermissions(strings.Split(permissions, ","))
	if err != nil {
		t.Fatalf("normalize %q: %v", permissions, err)
	}
	cap, err := f.st.CreateEndpoint(t.Context(), store.EndpointInput{
		WorkspaceID: f.ws.ID,
		Hash:        "hash-" + name,
		Prefix:      name[:4],
		DisplayName: name,
		Permissions: stored,
		Scope:       scope,
		InspectAll:  inspectAll,
		Expires:     f.now.Add(time.Hour),
		Now:         f.now,
	})
	if err != nil {
		t.Fatalf("create endpoint %q: %v", name, err)
	}
	f.caps[name] = cap
	return cap
}

func (f *fixture) create(t *testing.T, cap store.Capability, in Input) View {
	t.Helper()
	view, err := f.svc.Create(t.Context(), f.ws, cap, in)
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}
	return view
}

func replaceInput(path, base, content string) Input {
	return Input{
		Title: "Update readme",
		Files: []File{{Path: path, Operation: "replace", BaseSHA256: base, Content: content}},
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func sumHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("git is required: %v", err)
	}
	dir := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("README.md", "hello\n")
	write("notes/a.go", "package notes\n")
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-b", "main")
	git("add", "README.md", "notes/a.go")
	git("-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}

func TestCreateSealsProposalWithoutTouchingWorkTree(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "updated\n"))

	if view.Status != "validated" || view.CurrentValidation != "ok" {
		t.Fatalf("view = %+v", view)
	}
	if view.Eligible || !view.AwaitingApproval {
		t.Fatalf("propose capability should await approval: %+v", view)
	}
	if len(view.Files) != 1 || view.Files[0].Operation != "replace" || view.Files[0].BaseSHA256 != base {
		t.Fatalf("files = %+v", view.Files)
	}
	if view.InspectionPath != "/api/v1/proposals/"+view.ID {
		t.Fatalf("inspection path = %q", view.InspectionPath)
	}
	if strings.Contains(view.Diff, fx.root) {
		t.Fatalf("diff leaks the workspace root: %q", view.Diff)
	}
	if !strings.Contains(view.Diff, "-hello") || !strings.Contains(view.Diff, "+updated") {
		t.Fatalf("diff = %q", view.Diff)
	}
	if got := readFile(t, fx.root, "README.md"); got != "hello\n" {
		t.Fatalf("create wrote the work tree: %q", got)
	}
	if strings.Contains(view.Title, fx.root) || strings.Contains(view.BaseRevision, fx.root) {
		t.Fatal("view leaks filesystem paths")
	}
}

func TestApplyCapabilityAppliesWithoutApproval(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "applier", "apply,inspect_proposals", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "applied\n"))
	if !view.Eligible || view.AwaitingApproval {
		t.Fatalf("apply capability should be eligible: %+v", view)
	}

	result, err := fx.svc.Apply(t.Context(), fx.ws, cap, view.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if result.Status != "applied" {
		t.Fatalf("result = %+v", result)
	}
	if got := readFile(t, fx.root, "README.md"); got != "applied\n" {
		t.Fatalf("work tree = %q", got)
	}
	after, err := fx.svc.Inspect(t.Context(), fx.ws, cap, view.ID, true)
	if err != nil {
		t.Fatalf("inspect after apply: %v", err)
	}
	if after.CurrentValidation != "applied" || after.Status != "applied" {
		t.Fatalf("after = %+v", after)
	}
	if len(after.Files) != 1 || after.Files[0].Status != "applied" {
		t.Fatalf("after files = %+v", after.Files)
	}
}

func TestProposeRequiresOperatorApproval(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "approved-by-operator\n"))

	// Without approval the apply attempt is forbidden and the tree is untouched.
	if _, err := fx.svc.Apply(t.Context(), fx.ws, cap, view.ID); !errors.Is(err, changeset.ErrForbidden) {
		t.Fatalf("apply without approval err = %v", err)
	}
	if got := readFile(t, fx.root, "README.md"); got != "hello\n" {
		t.Fatalf("tree changed before approval: %q", got)
	}

	// Approve with the digest of the staged files, then apply.
	files, err := fx.st.ListChangesetFiles(t.Context(), view.ID)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	approved, err := fx.st.ApproveChangeset(t.Context(), view.ID, store.DigestFiles(files), fx.now.Add(time.Second))
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Status != "approved" {
		t.Fatalf("approved status = %q", approved.Status)
	}
	if _, err := fx.svc.Apply(t.Context(), fx.ws, cap, view.ID); err != nil {
		t.Fatalf("apply after approval: %v", err)
	}
	if got := readFile(t, fx.root, "README.md"); got != "approved-by-operator\n" {
		t.Fatalf("work tree = %q", got)
	}
}

func TestCreateRejectsInvalidInput(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))

	cases := []struct {
		name string
		in   Input
		want error
	}{
		{"empty title", Input{Files: []File{{Path: "README.md", Operation: "replace", BaseSHA256: base, Content: "x\n"}}}, changeset.ErrInvalid},
		{"blank title", Input{Title: "   ", Files: []File{{Path: "README.md", Operation: "replace", BaseSHA256: base, Content: "x\n"}}}, changeset.ErrInvalid},
		{"no files", Input{Title: "empty"}, changeset.ErrInvalid},
		{"control char in title", Input{Title: "bad\x00title", Files: []File{{Path: "README.md", Operation: "replace", BaseSHA256: base, Content: "x\n"}}}, changeset.ErrInvalid},
		{"oversize title", Input{Title: strings.Repeat("t", maxTitle+1), Files: []File{{Path: "README.md", Operation: "replace", BaseSHA256: base, Content: "x\n"}}}, changeset.ErrInvalid},
		{"too many files", Input{Title: "flood", Files: floodFiles(changeset.MaxProposalFiles + 1)}, ErrTooManyFiles},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fx.svc.Create(t.Context(), fx.ws, cap, tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func floodFiles(n int) []File {
	letter := func(i int) byte {
		return byte('a' + i%26)
	}
	digit := func(i int) byte {
		return byte('0' + i/26%10)
	}
	hundred := func(i int) byte {
		return byte('0' + i/676%10)
	}
	files := make([]File, 0, n)
	for i := 0; i < n; i++ {
		files = append(files, File{
			Path:      string([]byte{hundred(i), digit(i), letter(i)}) + ".txt",
			Operation: "create",
			Content:   "x\n",
		})
	}
	return files
}

func TestReadCapabilityCannotPropose(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "viewer", "read", false)
	base := sumHex([]byte("hello\n"))
	_, err := fx.svc.Create(t.Context(), fx.ws, cap, replaceInput("README.md", base, "nope\n"))
	if !errors.Is(err, changeset.ErrForbidden) {
		t.Fatalf("read capability create err = %v", err)
	}
}

func TestIdempotencyReplayAndConflict(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))
	in := replaceInput("README.md", base, "once\n")
	in.IdempotencyKey = "chat-42"

	first := fx.create(t, cap, in)
	// Same key and same payload replays the sealed proposal.
	again := fx.create(t, cap, in)
	if again.ID != first.ID {
		t.Fatalf("replay id = %q, want %q", again.ID, first.ID)
	}
	// Same key, different payload is a conflict.
	changed := replaceInput("README.md", base, "twice\n")
	changed.IdempotencyKey = "chat-42"
	if _, err := fx.svc.Create(t.Context(), fx.ws, cap, changed); !errors.Is(err, ErrIdempotency) {
		t.Fatalf("conflict err = %v", err)
	}
}

func TestCrossWorkspaceActorIsRejected(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	other, err := fx.st.CreateWorkspace(t.Context(), "other", fx.root, true, 1048576, "", "")
	if err != nil {
		t.Fatalf("create other workspace: %v", err)
	}
	base := sumHex([]byte("hello\n"))
	_, err = fx.svc.Create(t.Context(), other, cap, replaceInput("README.md", base, "x\n"))
	if !errors.Is(err, changeset.ErrForbidden) {
		t.Fatalf("cross-workspace err = %v", err)
	}
}

func TestInspectorSeesOthersProposalsOnlyWithInspectAll(t *testing.T) {
	fx := newFixture(t)
	owner := fx.endpoint(t, "owner", "propose", false)
	inspector := fx.endpoint(t, "inspector", "propose,inspect_proposals", false)
	overseer := fx.endpoint(t, "overseer", "propose,inspect_proposals", true)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, owner, replaceInput("README.md", base, "shared\n"))

	// Plain inspector: allowed to inspect by permission but not across endpoints.
	if _, err := fx.svc.Inspect(t.Context(), fx.ws, inspector, view.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("plain inspector err = %v", err)
	}
	// Overseer with InspectAll sees it.
	seen, err := fx.svc.Inspect(t.Context(), fx.ws, overseer, view.ID, false)
	if err != nil {
		t.Fatalf("overseer inspect: %v", err)
	}
	if seen.ID != view.ID {
		t.Fatalf("overseer saw %+v", seen)
	}
	// List only works with inspect_proposals.
	listed, err := fx.svc.List(t.Context(), fx.ws, overseer)
	if err != nil {
		t.Fatalf("overseer list: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != view.ID {
		t.Fatalf("listed = %+v", listed)
	}
	if _, err := fx.svc.List(t.Context(), fx.ws, inspector); err != nil {
		t.Fatalf("inspector list: %v", err)
	}
	readOnly := fx.endpoint(t, "viewer", "read", false)
	if _, err := fx.svc.List(t.Context(), fx.ws, readOnly); !errors.Is(err, changeset.ErrForbidden) {
		t.Fatalf("read-only list err = %v", err)
	}
}

func TestValidationReportsConflictAfterTreeChanges(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose,inspect_proposals", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "staged\n"))

	// Someone else changes the file under the sealed proposal.
	write := func(rel, content string) {
		full := filepath.Join(fx.root, rel)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("README.md", "moved-on\n")

	checked, err := fx.svc.Validate(t.Context(), fx.ws, cap, view.ID)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if checked.CurrentValidation != "conflict" {
		t.Fatalf("validation = %q", checked.CurrentValidation)
	}
	if len(checked.Files) != 1 || checked.Files[0].Status != "conflict" || checked.Files[0].Code != "conflict" {
		t.Fatalf("files = %+v", checked.Files)
	}
	if checked.Files[0].CurrentSHA256 != sumHex([]byte("moved-on\n")) {
		t.Fatalf("current hash = %q", checked.Files[0].CurrentSHA256)
	}
	if checked.Eligible {
		t.Fatal("conflicted proposal should not be eligible")
	}
}

func TestRevokedActorIsNotFound(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "kept\n"))

	if err := fx.st.RevokeCapability(t.Context(), cap.ID, fx.now.Add(time.Second)); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := fx.svc.Inspect(t.Context(), fx.ws, cap, view.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked inspect err = %v", err)
	}
	if _, err := fx.svc.Apply(t.Context(), fx.ws, cap, view.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked apply err = %v", err)
	}
}

func TestApplyRejectsStaleBaseHash(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "applier", "apply", false)
	write := func(rel, content string) {
		full := filepath.Join(fx.root, rel)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	// Create against the current hash, then move the file before apply.
	view := fx.create(t, cap, replaceInput("README.md", sumHex([]byte("hello\n")), "raced\n"))
	write("README.md", "someone-else\n")
	if _, err := fx.svc.Apply(t.Context(), fx.ws, cap, view.ID); err == nil {
		t.Fatal("apply succeeded on a stale base hash")
	}
	if got := readFile(t, fx.root, "README.md"); got != "someone-else\n" {
		t.Fatalf("tree = %q", got)
	}
}

// A sealed proposal is only re-inspectable by its owner with inspect_proposals;
// a plain propose capability sees it once at create and then not at all.
func TestOwnerInspectNeedsInspectProposalsPermission(t *testing.T) {
	fx := newFixture(t)
	cap := fx.endpoint(t, "writer", "propose", false)
	base := sumHex([]byte("hello\n"))
	view := fx.create(t, cap, replaceInput("README.md", base, "kept\n"))

	if _, err := fx.svc.Inspect(t.Context(), fx.ws, cap, view.ID, false); !errors.Is(err, changeset.ErrForbidden) {
		t.Fatalf("owner inspect without inspect_proposals err = %v", err)
	}
	updated, err := fx.st.UpdateEndpoint(t.Context(), cap.ID, "writer", "", "propose,inspect_proposals", "propose", "", false)
	if err != nil {
		t.Fatalf("update endpoint: %v", err)
	}
	seen, err := fx.svc.Inspect(t.Context(), fx.ws, updated, view.ID, false)
	if err != nil {
		t.Fatalf("owner inspect with inspect_proposals: %v", err)
	}
	if seen.ID != view.ID {
		t.Fatalf("seen = %+v", seen)
	}
}
