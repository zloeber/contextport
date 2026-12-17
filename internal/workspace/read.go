package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zloeber/contextport/internal/policy"
	"github.com/zloeber/contextport/internal/secretscan"
)

const (
	maxTreeEntries = 10000
	maxWalkFiles   = 10000
	readTimeout    = 2 * time.Second
)

// ErrNotFound means the path cannot be read.
var ErrNotFound = errors.New("not found")

var errWorkspaceRoot = errors.New("workspace root is not usable")

var errWorkspaceRead = errors.New("workspace read failed")

// Entry is one visible tree record.
// Type is "file" or "dir". SHA256 is empty for directories, binary files,
// and files whose bytes Blob will not return.
type Entry struct {
	Path   string
	Type   string
	Size   int64
	SHA256 string
}

// Blob is the UTF-8 body of one file.
type Blob struct {
	Path    string
	Size    int64
	SHA256  string
	Content string
}

// Match is one search hit. Line is 1-based.
type Match struct {
	Path    string
	Line    int
	Snippet string
}

// Reader lists and reads a working tree through the path policy.
type Reader struct {
	root *policy.Root
	opt  policy.Options
	scan *secretscan.Scanner
}

// New opens root. opt selects gitignore, size, and operator policy.
func New(root string, opt policy.Options) (*Reader, error) {
	opened, err := policy.Open(root)
	if err != nil {
		return nil, errWorkspaceRoot
	}
	scanOpt := secretscan.Options{ScanContent: true}
	if opt.MaxFileBytes > 0 && opt.MaxFileBytes <= int64(math.MaxInt) {
		scanOpt.MaxContentBytes = int(opt.MaxFileBytes)
	}
	return &Reader{
		root: opened,
		opt:  opt,
		scan: secretscan.New(scanOpt),
	}, nil
}

// Tree lists files the policy allows and directories that contain one.
// Binary files are included without a SHA256. The list stops at 10000 entries.
func (r *Reader) Tree(ctx context.Context) ([]Entry, error) {
	ctx, cancel := boundContext(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rules, err := r.rules(ctx)
	if err != nil {
		return nil, err
	}
	left := maxTreeEntries
	entries, _, err := r.collect(ctx, "", r.root.Path(), rules, map[string]struct{}{}, &left)
	if err != nil {
		return nil, r.scrub(err)
	}
	if entries == nil {
		return []Entry{}, nil
	}
	return entries, nil
}

// Blob returns the bytes of rel. Denied, binary, secret, and non-UTF-8 files are ErrNotFound.
func (r *Reader) Blob(ctx context.Context, rel string) (Blob, error) {
	ctx, cancel := boundContext(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Blob{}, err
	}
	cleaned, err := policy.Clean(rel)
	if err != nil {
		return Blob{}, ErrNotFound
	}
	rules, err := r.rulesFor(ctx, r.withTargets([]string{cleaned}))
	if err != nil {
		return Blob{}, err
	}
	data, err := r.readVisible(ctx, cleaned, rules)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Blob{}, err
		}
		return Blob{}, ErrNotFound
	}
	return Blob{
		Path:    cleaned,
		Size:    int64(len(data)),
		SHA256:  hashHex(data),
		Content: string(data),
	}, nil
}

// Search scans file text for query. regex selects Go regexp. max is the caller's hit cap.
// A bad pattern is returned as a regexp error. The walk stops at 10000 files.
func (r *Reader) Search(ctx context.Context, query, under string, regex bool, max int) ([]Match, error) {
	ctx, cancel := boundContext(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var re *regexp.Regexp
	if regex {
		compiled, err := regexp.Compile(query)
		if err != nil {
			return nil, r.scrub(err)
		}
		re = compiled
	}
	if max <= 0 {
		return []Match{}, nil
	}
	prefix, err := normalizeUnder(under)
	if err != nil {
		return nil, ErrNotFound
	}
	if prefix != "" && policy.MandatoryDeny(prefix) {
		return nil, ErrNotFound
	}
	rules, err := r.rules(ctx)
	if err != nil {
		return nil, err
	}
	matches := make([]Match, 0)
	seen := 0
	err = r.visitFiles(ctx, "", r.root.Path(), rules, map[string]struct{}{}, func(rel string) error {
		if !pathUnder(rel, prefix) {
			return nil
		}
		if seen >= maxWalkFiles {
			return errStop
		}
		data, err := r.readVisible(ctx, rel, rules)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return nil
		}
		seen++
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if !lineHit(re, query, line) {
				continue
			}
			matches = append(matches, Match{Path: rel, Line: i + 1, Snippet: line})
			if len(matches) >= max {
				return errStop
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStop) {
		return nil, r.scrub(err)
	}
	return matches, nil
}

// Status returns Inspect metadata without entries the path policy rejects.
func (r *Reader) Status(ctx context.Context) (Meta, error) {
	ctx, cancel := boundContext(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	meta, err := Inspect(ctx, r.root.Path())
	if err != nil {
		return Meta{}, r.scrub(err)
	}
	if len(meta.Entries) == 0 {
		return meta, nil
	}
	rels := make([]string, 0, len(meta.Entries))
	for _, entry := range meta.Entries {
		rel, cleanErr := policy.Clean(entry.Path)
		if cleanErr != nil {
			continue
		}
		rels = append(rels, rel)
	}
	rules, err := r.rulesFor(ctx, r.withTargets(rels))
	if err != nil {
		return Meta{}, err
	}
	kept := make([]StatusEntry, 0, len(meta.Entries))
	for _, entry := range meta.Entries {
		if err := ctx.Err(); err != nil {
			return Meta{}, err
		}
		rel, ok := r.keepStatus(entry.Path, rules)
		if !ok {
			continue
		}
		kept = append(kept, StatusEntry{Path: rel, Code: entry.Code})
	}
	meta.Entries = kept
	meta.Dirty = len(kept) > 0
	return meta, nil
}

func (r *Reader) collect(ctx context.Context, logical, resolved string, rules []policy.Rule, stack map[string]struct{}, left *int) ([]Entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if *left <= 0 {
		return nil, false, nil
	}
	if _, seen := stack[resolved]; seen {
		return nil, false, nil
	}
	stack[resolved] = struct{}{}
	defer delete(stack, resolved)

	listing, err := readNames(resolved)
	if err != nil {
		return nil, false, err
	}
	var out []Entry
	visible := false
	for _, de := range listing {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if *left <= 0 {
			break
		}
		rel := joinRel(logical, de.Name())
		if policy.MandatoryDeny(rel) {
			continue
		}
		isDir, target, info, ok := r.classify(rel, filepath.Join(resolved, de.Name()), de)
		if !ok {
			continue
		}
		if isDir {
			if !r.allowDir(rel, rules) {
				continue
			}
			sub, subVisible, err := r.collect(ctx, rel, target, rules, stack, left)
			if err != nil {
				return nil, false, err
			}
			if !subVisible {
				continue
			}
			visible = true
			if *left <= 0 {
				out = append(out, sub...)
				continue
			}
			*left--
			out = append(out, Entry{Path: rel, Type: "dir"})
			out = append(out, sub...)
			continue
		}
		include, binary := r.fileDecision(rel, target, info.Size(), rules)
		if !include {
			continue
		}
		entry := Entry{Path: rel, Type: "file", Size: info.Size()}
		if !binary {
			data, err := r.readFile(ctx, rel)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil, false, err
				}
				continue
			}
			entry.Size = int64(len(data))
			if r.exposeContent(rel, data) {
				entry.SHA256 = hashHex(data)
			}
		}
		if *left <= 0 {
			break
		}
		*left--
		out = append(out, entry)
		visible = true
	}
	return out, visible, nil
}

func (r *Reader) visitFiles(ctx context.Context, logical, resolved string, rules []policy.Rule, stack map[string]struct{}, fn func(rel string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, seen := stack[resolved]; seen {
		return nil
	}
	stack[resolved] = struct{}{}
	defer delete(stack, resolved)

	listing, err := readNames(resolved)
	if err != nil {
		return err
	}
	for _, de := range listing {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := joinRel(logical, de.Name())
		if policy.MandatoryDeny(rel) {
			continue
		}
		isDir, target, _, ok := r.classify(rel, filepath.Join(resolved, de.Name()), de)
		if !ok {
			continue
		}
		if isDir {
			if !r.allowDir(rel, rules) {
				continue
			}
			if err := r.visitFiles(ctx, rel, target, rules, stack, fn); err != nil {
				return err
			}
			continue
		}
		if err := fn(rel); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reader) withTargets(rels []string) []string {
	out := make([]string, 0, len(rels)*2)
	for _, rel := range rels {
		out = append(out, rel)
		abs, _, err := r.statResolved(rel)
		if err != nil {
			continue
		}
		target, err := r.relInside(abs)
		if err != nil || target == rel {
			continue
		}
		out = append(out, target)
	}
	return out
}

func (r *Reader) rulesFor(ctx context.Context, rels []string) ([]policy.Rule, error) {
	var rules []policy.Rule
	loaded := map[string]struct{}{}
	load := func(dir string) error {
		if _, ok := loaded[dir]; ok {
			return nil
		}
		loaded[dir] = struct{}{}
		rel := ".gitignore"
		if dir != "" {
			rel = dir + "/.gitignore"
		}
		return r.appendGitignore(ctx, rel, dir, &rules)
	}
	if err := load(""); err != nil {
		return nil, r.scrub(err)
	}
	for _, rel := range rels {
		parent := path.Dir(rel)
		if parent == "." || parent == "/" {
			continue
		}
		acc := ""
		for _, seg := range strings.Split(parent, "/") {
			if seg == "" || seg == "." {
				continue
			}
			acc = joinRel(acc, seg)
			if policy.MandatoryDeny(acc) {
				break
			}
			if err := load(acc); err != nil {
				return nil, r.scrub(err)
			}
		}
	}
	return rules, nil
}

func (r *Reader) rules(ctx context.Context) ([]policy.Rule, error) {
	var rules []policy.Rule
	err := r.collectRules(ctx, "", r.root.Path(), &rules, map[string]struct{}{})
	if err != nil {
		return nil, r.scrub(err)
	}
	return rules, nil
}

func (r *Reader) collectRules(ctx context.Context, logical, resolved string, rules *[]policy.Rule, stack map[string]struct{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, seen := stack[resolved]; seen {
		return nil
	}
	stack[resolved] = struct{}{}
	defer delete(stack, resolved)

	if err := r.appendGitignore(ctx, joinRel(logical, ".gitignore"), logical, rules); err != nil {
		return err
	}
	listing, err := readNames(resolved)
	if err != nil {
		return err
	}
	for _, de := range listing {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := joinRel(logical, de.Name())
		if policy.MandatoryDeny(rel) {
			continue
		}
		isDir, target, _, ok := r.classify(rel, filepath.Join(resolved, de.Name()), de)
		if !ok || !isDir {
			continue
		}
		if !r.allowDir(rel, *rules) {
			continue
		}
		if err := r.collectRules(ctx, rel, target, rules, stack); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reader) appendGitignore(ctx context.Context, rel, base string, rules *[]policy.Rule) error {
	if policy.MandatoryDeny(rel) {
		return nil
	}
	data, err := r.readGitignore(ctx, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, policy.ErrPath) || errors.Is(err, policy.ErrOversize) {
			return nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return nil
	}
	*rules = append(*rules, policy.ParseGitignore(base, string(data))...)
	return nil
}

func (r *Reader) readGitignore(ctx context.Context, rel string) ([]byte, error) {
	abs, err := r.root.Resolve(rel, true)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	if r.opt.MaxFileBytes <= 0 || info.Size() > r.opt.MaxFileBytes {
		return nil, policy.ErrOversize
	}
	return readLimited(ctx, abs, r.opt.MaxFileBytes)
}

func (r *Reader) readVisible(ctx context.Context, rel string, rules []policy.Rule) ([]byte, error) {
	abs, info, err := r.statResolved(rel)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, policy.ErrPath
	}
	include, binary := r.fileDecision(rel, abs, info.Size(), rules)
	if !include || binary {
		return nil, ErrNotFound
	}
	data, err := readLimited(ctx, abs, r.opt.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if !r.exposeContent(rel, data) {
		return nil, ErrNotFound
	}
	return data, nil
}

func (r *Reader) readFile(ctx context.Context, rel string) ([]byte, error) {
	abs, _, err := r.statResolved(rel)
	if err != nil {
		return nil, err
	}
	return readLimited(ctx, abs, r.opt.MaxFileBytes)
}

func (r *Reader) statResolved(rel string) (string, os.FileInfo, error) {
	abs, err := r.root.Resolve(rel, true)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", nil, err
	}
	return abs, info, nil
}

func (r *Reader) keepStatus(raw string, rules []policy.Rule) (string, bool) {
	rel, err := policy.Clean(raw)
	if err != nil {
		return "", false
	}
	size := int64(0)
	isDir := false
	if abs, info, err := r.statResolved(rel); err == nil {
		size = info.Size()
		isDir = info.IsDir()
		if target, terr := r.relInside(abs); terr == nil && target != rel {
			if !r.decidePath(target, isDir, size, rules) {
				return "", false
			}
		}
	}
	if !r.decidePath(rel, isDir, size, rules) {
		return "", false
	}
	return rel, true
}

func (r *Reader) decidePath(rel string, isDir bool, size int64, rules []policy.Rule) bool {
	return policy.Decide(policy.Input{
		Rel:        rel,
		IsDir:      isDir,
		Size:       size,
		Gitignored: policy.Ignored(rules, rel, isDir),
	}, r.opt) == nil
}

func (r *Reader) allowDir(rel string, rules []policy.Rule) bool {
	if rel == "" || policy.MandatoryDeny(rel) {
		return false
	}
	return r.decidePath(rel, true, 0, rules)
}

func (r *Reader) fileDecision(rel, abs string, size int64, rules []policy.Rule) (bool, bool) {
	include, binary := r.decideFile(rel, size, rules)
	if !include {
		return false, false
	}
	target, err := r.relInside(abs)
	if err != nil {
		return false, false
	}
	if target != rel {
		include, binary = r.decideFile(target, size, rules)
	}
	return include, binary
}

func (r *Reader) decideFile(rel string, size int64, rules []policy.Rule) (bool, bool) {
	err := policy.Decide(policy.Input{
		Rel:        rel,
		Size:       size,
		Gitignored: policy.Ignored(rules, rel, false),
	}, r.opt)
	if err == nil {
		return true, false
	}
	if errors.Is(err, policy.ErrBinary) {
		return true, true
	}
	return false, false
}

func (r *Reader) relInside(abs string) (string, error) {
	rel, err := filepath.Rel(r.root.Path(), abs)
	if err != nil {
		return "", policy.ErrPath
	}
	slash := string(filepath.Separator)
	if rel == ".." || strings.HasPrefix(rel, ".."+slash) {
		return "", policy.ErrPath
	}
	return policy.Clean(filepath.ToSlash(rel))
}

func (r *Reader) classify(rel, abs string, de os.DirEntry) (bool, string, os.FileInfo, bool) {
	info, err := de.Info()
	if err != nil {
		return false, "", nil, false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := r.root.Resolve(rel, true)
		if err != nil {
			return false, "", nil, false
		}
		st, err := os.Stat(resolved)
		if err != nil {
			return false, "", nil, false
		}
		return st.IsDir(), resolved, st, true
	}
	if info.IsDir() {
		return true, abs, info, true
	}
	return false, abs, info, true
}

func (r *Reader) exposeContent(rel string, data []byte) bool {
	return !rejectedContent(data) && !r.highSeverity(rel, data)
}

func (r *Reader) highSeverity(rel string, data []byte) bool {
	for _, finding := range r.scan.ScanContent(rel, data) {
		if finding.Severity == secretscan.SeverityHigh {
			return true
		}
	}
	return false
}

func (r *Reader) scrub(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrNotFound) {
		return err
	}
	if policyDenied(err) {
		return ErrNotFound
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return errWorkspaceRead
	}
	root := r.root.Path()
	if root != "" && strings.Contains(err.Error(), root) {
		return errWorkspaceRead
	}
	return err
}

func policyDenied(err error) bool {
	return errors.Is(err, policy.ErrPath) ||
		errors.Is(err, policy.ErrMandatory) ||
		errors.Is(err, policy.ErrGitignore) ||
		errors.Is(err, policy.ErrOperator) ||
		errors.Is(err, policy.ErrBinary) ||
		errors.Is(err, policy.ErrOversize)
}

func readNames(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil
}

func readLimited(ctx context.Context, abs string, max int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, policy.ErrPath
	}
	if max < 0 || info.Size() > max {
		return nil, policy.ErrOversize
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, policy.ErrOversize
	}
	return data, nil
}

func rejectedContent(data []byte) bool {
	return bytesIndex(data) || !utf8.Valid(data)
}

func bytesIndex(data []byte) bool {
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}

func lineHit(re *regexp.Regexp, query, line string) bool {
	if re != nil {
		return re.MatchString(line)
	}
	return strings.Contains(line, query)
}

func normalizeUnder(under string) (string, error) {
	if strings.TrimSpace(under) == "" {
		return "", nil
	}
	return policy.Clean(under)
}

func pathUnder(rel, under string) bool {
	if under == "" {
		return true
	}
	return rel == under || strings.HasPrefix(rel, under+"/")
}

func joinRel(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func hashHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func boundContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deadline, ok := ctx.Deadline(); ok && !deadline.After(time.Now().Add(readTimeout)) {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, readTimeout)
}

var errStop = errors.New("stop")
