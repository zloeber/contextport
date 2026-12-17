package policy

import (
	"errors"

	"github.com/zloeber/contextport/internal/filter"
)

var (
	// ErrPath means Clean rejected the path.
	ErrPath = errors.New("invalid path")
	// ErrMandatory means a mandatory deny matched. It cannot be lifted.
	ErrMandatory = errors.New("mandatory deny")
	// ErrGitignore means a honored gitignore rule excluded the path.
	ErrGitignore = errors.New("gitignored")
	// ErrOperator means the operator allow/deny policy excluded the path.
	ErrOperator = errors.New("operator policy")
	// ErrBinary means the file extension is binary.
	ErrBinary = errors.New("binary file")
	// ErrOversize means the file exceeds MaxFileBytes.
	ErrOversize = errors.New("file exceeds size limit")
)

// Input is one already-cleaned relative path.
type Input struct {
	Rel        string
	IsDir      bool
	Size       int64
	Gitignored bool
}

// Options configures Decide. Operator is consulted only when it is enabled.
type Options struct {
	HonorGitignore bool
	MaxFileBytes   int64
	Operator       *filter.Policy
}

// Decide applies mandatory deny, gitignore, the operator policy, binary
// extensions, then size. Directories skip binary and size checks.
// Rel must already be a successful Clean result.
func Decide(in Input, opt Options) error {
	if MandatoryDeny(in.Rel) {
		return ErrMandatory
	}
	if opt.HonorGitignore && in.Gitignored {
		return ErrGitignore
	}
	if opt.Operator != nil && opt.Operator.Enabled() && !opt.Operator.AllowPath(in.Rel) {
		return ErrOperator
	}
	if in.IsDir {
		return nil
	}
	if BinaryPath(in.Rel) {
		return ErrBinary
	}
	if opt.MaxFileBytes <= 0 || in.Size > opt.MaxFileBytes {
		return ErrOversize
	}
	return nil
}
