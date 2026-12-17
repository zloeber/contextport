package changeset

import (
	"context"
	"errors"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/store"
)

// PreviewFile is one staged path shown to the operator before approval.
// Diff is empty when the visibility gate hides the file.
type PreviewFile struct {
	Path      string
	Operation string
	Diff      string
}

// ApprovalPreview lists staged paths and unified diffs. A hidden file keeps
// its path and operation and omits the diff.
func (s *Stager) ApprovalPreview(ctx context.Context, ws store.Workspace, id string) ([]PreviewFile, error) {
	if _, err := s.changeset(ctx, ws.ID, id); err != nil {
		return nil, err
	}
	files, err := s.Store.ListChangesetFiles(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, err := s.stagingDir(id)
	if err != nil {
		return nil, err
	}
	root, err := policy.Open(ws.RootPath)
	if err != nil {
		return nil, errors.New("workspace unavailable")
	}
	out := make([]PreviewFile, 0, len(files))
	for _, file := range files {
		item := PreviewFile{Path: file.Path, Operation: file.Operation}
		rel, cleanErr := policy.Clean(file.Path)
		if cleanErr != nil || unsafePath(rel) || rel != file.Path {
			out = append(out, item)
			continue
		}
		staged, readErr := readStaged(dir, rel)
		if readErr != nil || !previewVisible(root, ws, rel, staged) {
			out = append(out, item)
			continue
		}
		var original []byte
		if file.Operation == "replace" {
			body, _, visErr := visibleOriginal(root, ws, rel)
			if visErr != nil {
				out = append(out, item)
				continue
			}
			original = body
		}
		item.Diff = unified(rel, original, staged)
		out = append(out, item)
	}
	return out, nil
}

func previewVisible(root *policy.Root, ws store.Workspace, rel string, staged []byte) bool {
	if rejectedText(staged) || highSeverity(rel, staged) {
		return false
	}
	ignored, err := gitIgnored(root, rel, ws.HonorGitignore, ws.MaxFileBytes)
	if err != nil {
		return false
	}
	operator, err := filter.NewPolicy(ws.Allow, ws.Deny)
	if err != nil {
		return false
	}
	if err := policy.Decide(policy.Input{
		Rel:        rel,
		Size:       int64(len(staged)),
		Gitignored: ignored,
	}, policy.Options{
		HonorGitignore: ws.HonorGitignore,
		MaxFileBytes:   ws.MaxFileBytes,
		Operator:       operator,
	}); err != nil {
		return false
	}
	return true
}
