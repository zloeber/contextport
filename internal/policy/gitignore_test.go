package policy

import (
	"strings"
	"testing"
	"time"
)

func TestParseGitignoreStarLog(t *testing.T) {
	rules := ParseGitignore("", "*.log\n")
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if rules[0].Base != "" || rules[0].Pattern != "*.log" || rules[0].Negate || rules[0].DirOnly || rules[0].Anchored {
		t.Fatalf("rule = %+v, want unanchored *.log at root", rules[0])
	}
	if !Ignored(rules, "a.log", false) {
		t.Fatalf("expected a.log to be ignored")
	}
	if !Ignored(rules, "dir/a.log", false) {
		t.Fatalf("expected dir/a.log to be ignored")
	}
	if Ignored(rules, "a.txt", false) {
		t.Fatalf("expected a.txt not to be ignored")
	}
}

func TestParseGitignoreNegation(t *testing.T) {
	rules := ParseGitignore("", "*.log\n!keep.log\n")
	if len(rules) != 2 {
		t.Fatalf("len(rules) = %d, want 2", len(rules))
	}
	if !rules[1].Negate || rules[1].Pattern != "keep.log" || rules[1].Anchored {
		t.Fatalf("negation rule = %+v", rules[1])
	}
	if Ignored(rules, "keep.log", false) {
		t.Fatalf("expected keep.log not to be ignored")
	}
	if Ignored(rules, "dir/keep.log", false) {
		t.Fatalf("expected dir/keep.log not to be ignored")
	}
	if !Ignored(rules, "a.log", false) {
		t.Fatalf("expected a.log to be ignored")
	}
	if !Ignored(rules, "dir/a.log", false) {
		t.Fatalf("expected dir/a.log to be ignored")
	}
}

func TestIgnoredLastMatchWins(t *testing.T) {
	rules := ParseGitignore("", "!keep.log\n*.log\n")
	if !Ignored(rules, "keep.log", false) {
		t.Fatalf("expected a later ignore rule to win over negation")
	}
}

func TestParseGitignoreAnchoredRoot(t *testing.T) {
	rules := ParseGitignore("", "/root.txt\n")
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if !rules[0].Anchored || rules[0].Pattern != "root.txt" || rules[0].DirOnly || rules[0].Negate {
		t.Fatalf("rule = %+v, want anchored root.txt", rules[0])
	}
	if !Ignored(rules, "root.txt", false) {
		t.Fatalf("expected root.txt to be ignored")
	}
	if Ignored(rules, "dir/root.txt", false) {
		t.Fatalf("expected dir/root.txt not to be ignored")
	}
}

func TestParseGitignoreDirOnly(t *testing.T) {
	rules := ParseGitignore("", "build/\n")
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
	if !rules[0].DirOnly || rules[0].Anchored || rules[0].Pattern != "build" {
		t.Fatalf("rule = %+v, want unanchored dir-only build", rules[0])
	}
	if !Ignored(rules, "build", true) {
		t.Fatalf("expected directory build to be ignored")
	}
	if Ignored(rules, "build", false) {
		t.Fatalf("expected file build not to be ignored")
	}
	if !Ignored(rules, "build/out.o", false) {
		t.Fatalf("expected build/out.o to be ignored")
	}
	if !Ignored(rules, "build/nested/out.o", false) {
		t.Fatalf("expected build/nested/out.o to be ignored")
	}
	if Ignored(rules, "build.log", false) {
		t.Fatalf("expected file build.log not to be ignored")
	}
	if !Ignored(rules, "sub/build", true) {
		t.Fatalf("expected sub/build directory to be ignored")
	}
	if !Ignored(rules, "sub/build/out.o", false) {
		t.Fatalf("expected sub/build/out.o to be ignored")
	}
}

func TestParseGitignoreSkipsBlanksAndComments(t *testing.T) {
	rules := ParseGitignore("", "\n  \n# comments\n  # also a comment\n# *.log\n")
	if len(rules) != 0 {
		t.Fatalf("len(rules) = %d, want 0", len(rules))
	}
	if Ignored(rules, "a.log", false) {
		t.Fatalf("expected comments not to ignore a.log")
	}
	if Ignored(rules, "README.md", false) {
		t.Fatalf("expected comments not to ignore README.md")
	}

	rules = ParseGitignore("", "# comments\n\n*.log\n")
	if !Ignored(rules, "a.log", false) {
		t.Fatalf("expected *.log after comments to ignore a.log")
	}
	if Ignored(rules, "README.md", false) {
		t.Fatalf("expected README.md not to be ignored")
	}
}

func TestParseGitignoreBase(t *testing.T) {
	rules := ParseGitignore("sub", "*.log\n/root.txt\nbuild/\n")
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3", len(rules))
	}
	if rules[0].Base != "sub" || rules[1].Base != "sub" || rules[2].Base != "sub" {
		t.Fatalf("bases = %q %q %q, want sub", rules[0].Base, rules[1].Base, rules[2].Base)
	}
	if !rules[1].Anchored || rules[1].Pattern != "root.txt" {
		t.Fatalf("anchored rule = %+v", rules[1])
	}
	if !Ignored(rules, "sub/a.log", false) {
		t.Fatalf("expected sub/a.log to be ignored")
	}
	if !Ignored(rules, "sub/dir/a.log", false) {
		t.Fatalf("expected sub/dir/a.log to be ignored")
	}
	if Ignored(rules, "a.log", false) {
		t.Fatalf("expected a.log outside the gitignore base not to be ignored")
	}
	if !Ignored(rules, "sub/root.txt", false) {
		t.Fatalf("expected sub/root.txt to be ignored")
	}
	if Ignored(rules, "sub/dir/root.txt", false) {
		t.Fatalf("expected sub/dir/root.txt not to be ignored")
	}
	if Ignored(rules, "root.txt", false) {
		t.Fatalf("expected root.txt outside the gitignore base not to be ignored")
	}
	if !Ignored(rules, "sub/build", true) {
		t.Fatalf("expected sub/build directory to be ignored")
	}
	if !Ignored(rules, "sub/build/out.o", false) {
		t.Fatalf("expected sub/build/out.o to be ignored")
	}
	if Ignored(rules, "build/out.o", false) {
		t.Fatalf("expected build/out.o outside the gitignore base not to be ignored")
	}
}

func TestIgnoredDoubleStarAndSingleWildcards(t *testing.T) {
	rules := ParseGitignore("", "dir/**/file.txt\n")
	if !rules[0].Anchored || rules[0].Pattern != "dir/**/file.txt" {
		t.Fatalf("rule = %+v", rules[0])
	}
	if !Ignored(rules, "dir/file.txt", false) {
		t.Fatalf("expected dir/file.txt to be ignored by **")
	}
	if !Ignored(rules, "dir/a/file.txt", false) {
		t.Fatalf("expected dir/a/file.txt to be ignored by **")
	}
	if Ignored(rules, "dir/a/b.txt", false) {
		t.Fatalf("expected dir/a/b.txt not to be ignored")
	}
	if Ignored(rules, "file.txt", false) {
		t.Fatalf("expected file.txt not to be ignored")
	}

	star := ParseGitignore("", "dir/*.txt\n")
	if !Ignored(star, "dir/a.txt", false) {
		t.Fatalf("expected dir/a.txt to be ignored by *")
	}
	if Ignored(star, "dir/sub/a.txt", false) {
		t.Fatalf("expected * not to cross directories")
	}

	question := ParseGitignore("", "a?.txt\n")
	if !Ignored(question, "ab.txt", false) {
		t.Fatalf("expected ab.txt to be ignored by ?")
	}
	if Ignored(question, "a.txt", false) {
		t.Fatalf("expected a.txt not to match ?")
	}
	if Ignored(question, "abc.txt", false) {
		t.Fatalf("expected abc.txt not to match a single ?")
	}
	if Ignored(question, "a/b.txt", false) {
		t.Fatalf("expected ? not to cross directories")
	}
}

func TestIgnoredAcrossGitignoreFiles(t *testing.T) {
	rules := append(ParseGitignore("", "*.log\n"), ParseGitignore("dir", "!keep.log\n")...)
	if Ignored(rules, "dir/keep.log", false) {
		t.Fatalf("expected a later negation in dir to un-ignore dir/keep.log")
	}
	if !Ignored(rules, "dir/a.log", false) {
		t.Fatalf("expected dir/a.log to stay ignored")
	}
	if !Ignored(rules, "other/keep.log", false) {
		t.Fatalf("expected other/keep.log to stay ignored")
	}
}

func TestGitignorePatternWithoutSlashIgnoresDirectoryChildren(t *testing.T) {
	rules := ParseGitignore("", "node_modules\n")
	if !Ignored(rules, "node_modules", false) {
		t.Fatalf("expected file node_modules to be ignored")
	}
	if !Ignored(rules, "node_modules", true) {
		t.Fatalf("expected directory node_modules to be ignored")
	}
	if !Ignored(rules, "node_modules/x/index.js", false) {
		t.Fatalf("expected node_modules/x/index.js to be ignored")
	}
}

func TestGitignoreTrailingSlashMatchesDirectoriesOnly(t *testing.T) {
	rules := ParseGitignore("", "node_modules/\n")
	if Ignored(rules, "node_modules", false) {
		t.Fatalf("expected file node_modules not to be ignored by a trailing slash")
	}
	if !Ignored(rules, "node_modules", true) {
		t.Fatalf("expected directory node_modules to be ignored")
	}
	if !Ignored(rules, "node_modules/x/index.js", false) {
		t.Fatalf("expected node_modules/x/index.js to be ignored")
	}
}

func TestGitignoreNegationCannotReincludeExcludedParent(t *testing.T) {
	contents := ParseGitignore("", "node_modules/*\n!node_modules/keep.js\n")
	if Ignored(contents, "node_modules/keep.js", false) {
		t.Fatalf("expected node_modules/keep.js to be re-included when only contents are excluded")
	}
	if !Ignored(contents, "node_modules/drop.js", false) {
		t.Fatalf("expected node_modules/drop.js to stay ignored")
	}

	directory := ParseGitignore("", "node_modules\n!node_modules/keep.js\n")
	if !Ignored(directory, "node_modules/keep.js", false) {
		t.Fatalf("expected node_modules/keep.js to stay ignored when the parent directory is excluded")
	}
	if !Ignored(directory, "node_modules", true) {
		t.Fatalf("expected directory node_modules to stay ignored")
	}
}

func TestLongGitignoreRuleStillHidesNamedPath(t *testing.T) {
	name := strings.Repeat("a", 200) + ".log"
	if len(name) <= 128 || len(name) >= 4096 {
		t.Fatalf("pattern length = %d", len(name))
	}
	rules := ParseGitignore("", name+"\n")
	if !Ignored(rules, name, false) {
		t.Fatalf("expected the long named path to be ignored")
	}
	if Ignored(rules, "README.md", false) {
		t.Fatalf("expected README.md to stay visible")
	}
}

func TestNestedStarPatternDoesNotExplode(t *testing.T) {
	rules := ParseGitignore("", "*a*a*a*a*b\n")
	target := strings.Repeat("a", 32) + "b"
	start := time.Now()
	if !Ignored(rules, target, false) {
		t.Fatalf("over-bound pattern left %q readable", target)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("nested-star match took %s", elapsed)
	}
}

func TestOverBoundGitignoreStillHides(t *testing.T) {
	rules := ParseGitignore("", "**/build/**/*.o\n")
	start := time.Now()
	if !Ignored(rules, "build/foo.o", false) {
		t.Fatalf("expected build/foo.o to be ignored")
	}
	if !Ignored(rules, "src/build/out/foo.o", false) {
		t.Fatalf("expected src/build/out/foo.o to be ignored")
	}
	if !Ignored(rules, "build/x/file.o", false) {
		t.Fatalf("expected build/x/file.o to be ignored")
	}
	if Ignored(rules, "README.md", false) {
		t.Fatalf("expected README.md not to be ignored")
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("multi-star match took %s", elapsed)
	}
	parent := ParseGitignore("", "build\n!**/build/**/*.o\n")
	if !Ignored(parent, "build/x/file.o", false) {
		t.Fatalf("negation unhid a file under an excluded directory")
	}
	only := ParseGitignore("", "!**/build/**/*.o\n")
	if Ignored(only, "README.md", false) {
		t.Fatalf("negation hid an unrelated file")
	}
	if Ignored(only, "notes.txt", false) {
		t.Fatalf("negation hid notes.txt")
	}
}

func TestGitignoreUnanchoredPatternIgnoresNestedChildren(t *testing.T) {
	rules := ParseGitignore("", "foo\n")
	if !Ignored(rules, "foo", false) {
		t.Fatalf("expected file foo to be ignored")
	}
	if !Ignored(rules, "foo", true) {
		t.Fatalf("expected directory foo to be ignored")
	}
	if !Ignored(rules, "dir/foo", false) {
		t.Fatalf("expected file dir/foo to be ignored")
	}
	if !Ignored(rules, "dir/foo/bar.go", false) {
		t.Fatalf("expected dir/foo/bar.go to be ignored")
	}
}
