package policy

import (
	"path"
	"strings"
)

// maxGitignorePatternLen is the longest pattern this process will evaluate.
// A longer pattern is not applied, so it neither hides nor unhides a path.
const maxGitignorePatternLen = 4096

// Rule is one parsed gitignore line.
type Rule struct {
	Base     string
	Pattern  string
	Negate   bool
	DirOnly  bool
	Anchored bool
}

// ParseGitignore parses a gitignore file whose directory is base.
// base is "" at the workspace root. Blank lines and comments are skipped.
func ParseGitignore(base, text string) []Rule {
	base = strings.Trim(base, "/")
	var rules []Rule
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		rule := Rule{Base: base}
		if line[0] == '!' {
			rule.Negate = true
			line = strings.TrimSpace(line[1:])
			if line == "" {
				continue
			}
		}
		if strings.HasSuffix(line, "/") {
			rule.DirOnly = true
			line = strings.TrimRight(line, "/")
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			rule.Anchored = true
			line = strings.TrimLeft(line, "/")
		}
		if line == "" {
			continue
		}
		rule.Pattern = line
		rules = append(rules, rule)
	}
	return rules
}

// Ignored reports whether rel is ignored. The last matching rule wins.
// A pattern with no trailing slash matches a file or directory of that name,
// and a matched directory excludes everything under it. A later negation cannot
// re-include a file whose parent directory is excluded.
// rel is relative to the workspace root. isDir is true when rel is a directory.
func Ignored(rules []Rule, rel string, isDir bool) bool {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return false
	}
	if parent := path.Dir(rel); parent != "." && parent != "/" && Ignored(rules, parent, true) {
		return true
	}
	ignored := false
	for _, rule := range rules {
		target, ok := pathFromBase(rule.Base, rel)
		if !ok {
			continue
		}
		if matchRule(rule, target, isDir) {
			ignored = !rule.Negate
		}
	}
	return ignored
}

func pathFromBase(base, rel string) (string, bool) {
	if rel == "" {
		return "", false
	}
	if base == "" || base == "." {
		return rel, true
	}
	prefix := base + "/"
	if !strings.HasPrefix(rel, prefix) {
		return "", false
	}
	return rel[len(prefix):], true
}

func matchRule(rule Rule, target string, isDir bool) bool {
	if len(rule.Pattern) > maxGitignorePatternLen {
		return false
	}
	if rule.DirOnly {
		return matchDirOnly(rule, target, isDir)
	}
	if rule.Anchored {
		return globMatch(rule.Pattern, target)
	}
	return wildMatch(rule.Pattern, path.Base(target))
}

func matchDirOnly(rule Rule, target string, isDir bool) bool {
	parts := strings.Split(target, "/")
	if rule.Anchored {
		if globMatch(rule.Pattern, target) && isDir {
			return true
		}
		for i := 1; i < len(parts); i++ {
			if globMatch(rule.Pattern, strings.Join(parts[:i], "/")) {
				return true
			}
		}
		return false
	}
	for i, part := range parts {
		if !wildMatch(rule.Pattern, part) {
			continue
		}
		if i == len(parts)-1 {
			return isDir
		}
		return true
	}
	return false
}

func globMatch(pattern, name string) bool {
	return matchSegs(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegs(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		if matchSegs(pat[1:], segs) {
			return true
		}
		if len(segs) == 0 {
			return false
		}
		return matchSegs(pat, segs[1:])
	}
	if len(segs) == 0 || !wildMatch(pat[0], segs[0]) {
		return false
	}
	return matchSegs(pat[1:], segs[1:])
}

// wildMatch reports whether pat matches s. * and ? do not cross '/'.
// Matching is O(len(pat) * len(s)). A pattern past the length cap does not match.
func wildMatch(pat, s string) bool {
	if len(pat) > maxGitignorePatternLen {
		return false
	}
	pr := []rune(pat)
	sr := []rune(s)
	n, m := len(pr), len(sr)
	prev := make([]bool, m+1)
	cur := make([]bool, m+1)
	prev[0] = true
	for i := 0; i < n; i++ {
		clear(cur)
		switch pr[i] {
		case '*':
			cur[0] = prev[0]
			for j := 1; j <= m; j++ {
				if sr[j-1] == '/' {
					cur[j] = prev[j]
					continue
				}
				cur[j] = prev[j] || cur[j-1]
			}
		case '?':
			for j := 1; j <= m; j++ {
				if sr[j-1] == '/' {
					continue
				}
				cur[j] = prev[j-1]
			}
		default:
			for j := 1; j <= m; j++ {
				cur[j] = prev[j-1] && sr[j-1] == pr[i]
			}
		}
		prev, cur = cur, prev
	}
	return prev[m]
}
