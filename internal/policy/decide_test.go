package policy

import (
	"testing"

	"github.com/zloeber/contextport/internal/filter"
)

func TestDecideMandatoryBeforeGitignoreAndOperator(t *testing.T) {
	allowSrc, err := filter.NewPolicy("src/**", "")
	if err != nil {
		t.Fatalf("NewPolicy(src/**) error = %v", err)
	}
	empty, err := filter.NewPolicy("", "")
	if err != nil {
		t.Fatalf("NewPolicy(empty) error = %v", err)
	}

	err = Decide(Input{Rel: ".env", Gitignored: false, Size: 4}, Options{
		HonorGitignore: true,
		MaxFileBytes:   1024,
		Operator:       allowSrc,
	})
	if err != ErrMandatory {
		t.Fatalf("Decide(.env, allow src/**) = %v, want ErrMandatory", err)
	}

	err = Decide(Input{Rel: ".env", Gitignored: false, Size: 4}, Options{
		HonorGitignore: true,
		MaxFileBytes:   1024,
		Operator:       empty,
	})
	if err != ErrMandatory {
		t.Fatalf("Decide(.env, empty operator) = %v, want ErrMandatory", err)
	}

	err = Decide(Input{Rel: "node_modules/keep.js", Gitignored: false, Size: 4}, Options{
		HonorGitignore: true,
		MaxFileBytes:   1024,
	})
	if err != ErrMandatory {
		t.Fatalf("Decide(node_modules/keep.js, gitignore negation) = %v, want ErrMandatory", err)
	}

	err = Decide(Input{Rel: ".env", Gitignored: true, Size: 4}, Options{
		HonorGitignore: true,
		MaxFileBytes:   1024,
	})
	if err != ErrMandatory {
		t.Fatalf("Decide(.env, gitignored) = %v, want ErrMandatory", err)
	}
}

func TestDecideEmptyOperatorAllowsSourceFile(t *testing.T) {
	empty, err := filter.NewPolicy("", "")
	if err != nil {
		t.Fatalf("NewPolicy(empty) error = %v", err)
	}
	err = Decide(Input{Rel: "src/main.go", Size: 12}, Options{
		MaxFileBytes: 1024,
		Operator:     empty,
	})
	if err != nil {
		t.Fatalf("Decide(src/main.go) = %v, want nil", err)
	}
}

func TestDecideBinaryBeforeSize(t *testing.T) {
	err := Decide(Input{Rel: "image.png", Size: 500}, Options{MaxFileBytes: 10})
	if err != ErrBinary {
		t.Fatalf("Decide(image.png) = %v, want ErrBinary", err)
	}
}

func TestDecideOversize(t *testing.T) {
	err := Decide(Input{Rel: "notes.txt", Size: 11}, Options{MaxFileBytes: 10})
	if err != ErrOversize {
		t.Fatalf("Decide(size max+1) = %v, want ErrOversize", err)
	}

	err = Decide(Input{Rel: "notes.txt", Size: 10}, Options{MaxFileBytes: 10})
	if err != nil {
		t.Fatalf("Decide(size == max) = %v, want nil", err)
	}

	err = Decide(Input{Rel: "notes.txt", Size: 0}, Options{MaxFileBytes: 0})
	if err != ErrOversize {
		t.Fatalf("Decide(max <= 0) = %v, want ErrOversize", err)
	}

	err = Decide(Input{Rel: "notes.txt", Size: 0}, Options{MaxFileBytes: -1})
	if err != ErrOversize {
		t.Fatalf("Decide(max < 0) = %v, want ErrOversize", err)
	}
}

func TestDecideDirectorySkipsBinaryAndSize(t *testing.T) {
	err := Decide(Input{Rel: "image.png", IsDir: true, Size: 1 << 40}, Options{MaxFileBytes: 1})
	if err != nil {
		t.Fatalf("Decide(directory image.png) = %v, want nil", err)
	}

	err = Decide(Input{Rel: "src", IsDir: true, Size: 0}, Options{MaxFileBytes: 0})
	if err != nil {
		t.Fatalf("Decide(directory, max <= 0) = %v, want nil", err)
	}
}

func TestDecideGitignoreOnlyWhenHonored(t *testing.T) {
	err := Decide(Input{Rel: "ignored.txt", Gitignored: true, Size: 3}, Options{
		HonorGitignore: true,
		MaxFileBytes:   100,
	})
	if err != ErrGitignore {
		t.Fatalf("Decide(gitignored, honored) = %v, want ErrGitignore", err)
	}

	err = Decide(Input{Rel: "ignored.txt", Gitignored: true, Size: 3}, Options{
		HonorGitignore: false,
		MaxFileBytes:   100,
	})
	if err != nil {
		t.Fatalf("Decide(gitignored, not honored) = %v, want nil", err)
	}

	err = Decide(Input{Rel: "ignored.txt", Gitignored: false, Size: 3}, Options{
		HonorGitignore: true,
		MaxFileBytes:   100,
	})
	if err != nil {
		t.Fatalf("Decide(not gitignored) = %v, want nil", err)
	}
}

func TestDecideOperatorAfterGitignore(t *testing.T) {
	limited, err := filter.NewPolicy("src/**", "")
	if err != nil {
		t.Fatalf("NewPolicy error = %v", err)
	}

	err = Decide(Input{Rel: "docs/readme.md", Size: 4}, Options{
		MaxFileBytes: 100,
		Operator:     limited,
	})
	if err != ErrOperator {
		t.Fatalf("Decide(outside allow) = %v, want ErrOperator", err)
	}

	denied, err := filter.NewPolicy("src/**", "src/private/**")
	if err != nil {
		t.Fatalf("NewPolicy error = %v", err)
	}
	err = Decide(Input{Rel: "src/private/note.txt", Size: 4}, Options{
		MaxFileBytes: 100,
		Operator:     denied,
	})
	if err != ErrOperator {
		t.Fatalf("Decide(operator deny) = %v, want ErrOperator", err)
	}

	err = Decide(Input{Rel: "src/main.go", Size: 4}, Options{
		MaxFileBytes: 100,
		Operator:     denied,
	})
	if err != nil {
		t.Fatalf("Decide(allowed src file) = %v, want nil", err)
	}

	err = Decide(Input{Rel: "docs/ignored.txt", Gitignored: true, Size: 4}, Options{
		HonorGitignore: true,
		MaxFileBytes:   100,
		Operator:       limited,
	})
	if err != ErrGitignore {
		t.Fatalf("Decide(gitignored and outside allow) = %v, want ErrGitignore", err)
	}
}
