package publish

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/store"
)

const (
	DefaultDeny     = ".env,.env.*,secrets/**,*.pem,*.key,id_rsa,id_ed25519"
	maxContentScans = 40
	maxDisplayBytes = 512 * 1024
	defaultTTL      = 24 * time.Hour
	maxTTL          = 7 * 24 * time.Hour
)

var ErrNotFound = errors.New("not found")

type SecretBlockError struct {
	Findings []secretscan.Finding
}

func (e *SecretBlockError) Error() string {
	return "publication blocked by secret scan"
}

type Source interface {
	ValidateToken(context.Context) error
	GetRepo(context.Context, string, string) (*github.RepoInfo, error)
	GetTree(context.Context, string, string, string) (*github.Tree, error)
	GetBlob(context.Context, string, string, string) ([]byte, error)
	GetCommits(context.Context, string, string, string) ([]github.CommitInfo, error)
}

type Service struct {
	store       *store.Store
	source      Source
	scanner     *secretscan.Scanner
	scanContent bool
	now         func() time.Time
}

type File struct {
	Path     string
	SHA      string
	Size     int
	Content  string
	Binary   bool
	TooLarge bool
}

func New(st *store.Store, source Source, scanner *secretscan.Scanner, scanContent bool) *Service {
	if scanner == nil {
		scanner = secretscan.New(secretscan.Options{ScanContent: scanContent})
	}
	return &Service{store: st, source: source, scanner: scanner, scanContent: scanContent, now: time.Now}
}

func (s *Service) AddRepository(ctx context.Context, ownerRepo, branch, allow, deny string) (store.Repository, error) {
	owner, name, err := github.ParseOwnerRepo(ownerRepo)
	if err != nil {
		return store.Repository{}, err
	}
	if _, err := filter.NewPolicy(allow, deny); err != nil {
		return store.Repository{}, err
	}
	info, err := s.source.GetRepo(ctx, owner, name)
	if err != nil {
		return store.Repository{}, err
	}
	if branch == "" {
		branch = info.DefaultBranch
	}
	if branch == "" {
		branch = "main"
	}
	if _, err := s.source.GetTree(ctx, owner, name, branch); err != nil {
		return store.Repository{}, err
	}
	return s.store.CreateRepository(ctx, owner, name, branch, allow, deny)
}

func (s *Service) Scan(ctx context.Context, id string) ([]secretscan.Finding, error) {
	repo, err := s.store.GetRepository(ctx, id)
	if err != nil {
		return nil, err
	}
	findings, err := s.scan(ctx, repo)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveScan(ctx, id, findings, s.now()); err != nil {
		return nil, err
	}
	return findings, nil
}

func (s *Service) Publish(ctx context.Context, repositoryID string, ttl time.Duration) (string, store.Publication, error) {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if ttl > maxTTL {
		return "", store.Publication{}, fmt.Errorf("lifetime must be %s or less", maxTTL)
	}
	repo, err := s.store.GetRepository(ctx, repositoryID)
	if err != nil {
		return "", store.Publication{}, err
	}
	findings, err := s.scan(ctx, repo)
	if err != nil {
		return "", store.Publication{}, err
	}
	if err := s.store.SaveScan(ctx, repo.ID, findings, s.now()); err != nil {
		return "", store.Publication{}, err
	}
	if hasHigh(findings) {
		return "", store.Publication{}, &SecretBlockError{Findings: findings}
	}
	raw, hash, prefix, err := NewToken()
	if err != nil {
		return "", store.Publication{}, err
	}
	now := s.now()
	pub, err := s.store.CreatePublication(ctx, repo.ID, hash, prefix, now.Add(ttl), now)
	if err != nil {
		return "", store.Publication{}, err
	}
	return raw, pub, nil
}

func (s *Service) Resolve(ctx context.Context, rawToken string) (store.Publication, store.Repository, error) {
	pub, err := s.store.FindPublication(ctx, HashToken(rawToken))
	if err != nil {
		return store.Publication{}, store.Repository{}, ErrNotFound
	}
	if pub.Status(s.now()) != "active" {
		return store.Publication{}, store.Repository{}, ErrNotFound
	}
	repo, err := s.store.GetRepository(ctx, pub.RepositoryID)
	if err != nil {
		return store.Publication{}, store.Repository{}, ErrNotFound
	}
	return pub, repo, nil
}

func (s *Service) VisibleTree(ctx context.Context, repo store.Repository) (*github.Tree, error) {
	return s.visibleTree(ctx, repo)
}

func (s *Service) ReadFile(ctx context.Context, repo store.Repository, filePath string) (File, error) {
	policy, err := filter.NewPolicy(repo.Allow, repo.Deny)
	if err != nil {
		return File{}, err
	}
	if !policy.AllowPath(filePath) {
		return File{}, ErrNotFound
	}
	tree, err := s.visibleTree(ctx, repo)
	if err != nil {
		return File{}, err
	}
	var match *github.TreeEntry
	for i := range tree.Tree {
		entry := &tree.Tree[i]
		if entry.Type == "blob" && entry.Path == filePath {
			match = entry
			break
		}
	}
	if match == nil {
		return File{}, ErrNotFound
	}
	file := File{Path: match.Path, SHA: match.SHA, Size: match.Size}
	if match.Size > maxDisplayBytes || binaryExtension(match.Path) {
		file.TooLarge = match.Size > maxDisplayBytes
		file.Binary = true
		return file, nil
	}
	body, err := s.source.GetBlob(ctx, repo.Owner, repo.Name, match.SHA)
	if err != nil {
		return File{}, err
	}
	if len(body) > maxDisplayBytes || !utf8.Valid(body) || containsNUL(body) {
		file.Binary = true
		file.TooLarge = len(body) > maxDisplayBytes
		return file, nil
	}
	file.Content = string(body)
	file.Size = len(body)
	return file, nil
}

func (s *Service) Ping(ctx context.Context) error {
	return s.source.ValidateToken(ctx)
}

func (s *Service) Commits(ctx context.Context, repo store.Repository) ([]github.CommitInfo, error) {
	return s.source.GetCommits(ctx, repo.Owner, repo.Name, repo.Branch)
}

func (s *Service) Record(ctx context.Context, publicationID, action, path, remote string) {
	_ = s.store.AddAudit(ctx, publicationID, action, path, remote, s.now())
}

func (s *Service) visibleTree(ctx context.Context, repo store.Repository) (*github.Tree, error) {
	policy, err := filter.NewPolicy(repo.Allow, repo.Deny)
	if err != nil {
		return nil, err
	}
	tree, err := s.source.GetTree(ctx, repo.Owner, repo.Name, repo.Branch)
	if err != nil {
		return nil, err
	}
	return filter.FilterTree(tree, policy), nil
}

func (s *Service) scan(ctx context.Context, repo store.Repository) ([]secretscan.Finding, error) {
	tree, err := s.visibleTree(ctx, repo)
	if err != nil {
		return nil, err
	}
	entries := make([]secretscan.Entry, 0, len(tree.Tree))
	for _, entry := range tree.Tree {
		entries = append(entries, secretscan.Entry{Path: entry.Path, Type: entry.Type, Size: entry.Size})
	}
	findings := s.scanner.ScanEntries(entries)
	if s.scanContent {
		scanned := 0
		for _, entry := range tree.Tree {
			if entry.Type != "blob" || scanned >= maxContentScans {
				continue
			}
			if !s.scanner.ShouldScanContent(entry.Path, entry.Size) {
				continue
			}
			body, err := s.source.GetBlob(ctx, repo.Owner, repo.Name, entry.SHA)
			if err != nil {
				return nil, err
			}
			scanned++
			findings = append(findings, s.scanner.ScanContent(entry.Path, body)...)
		}
		secretscan.SortFindings(findings)
	}
	if findings == nil {
		findings = []secretscan.Finding{}
	}
	return findings, nil
}

func NewToken() (raw, hash, prefix string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), raw[:6], nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func hasHigh(findings []secretscan.Finding) bool {
	for _, finding := range findings {
		if finding.Severity == secretscan.SeverityHigh {
			return true
		}
	}
	return false
}

func binaryExtension(filePath string) bool {
	scanner := secretscan.New(secretscan.Options{ScanContent: true, MaxContentBytes: 1 << 30})
	return !scanner.ShouldScanContent(filePath, 1)
}

func containsNUL(body []byte) bool {
	for _, b := range body {
		if b == 0 {
			return true
		}
	}
	return false
}
