package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/secretscan"
)

const maxContentScans = 40

const maxShownFindings = 40

const maxFlashPaths = 8

type visibleScan struct {
	Findings   []secretscan.Finding
	ContentCut bool
}

type scanReport struct {
	at       time.Time
	findings []findingView
	more     int
}

// scanVisible walks paths the operator policy still exposes.
// Denied paths are not read. The error text does not include root.
func scanVisible(root, allow, deny string, scanContent bool) (visibleScan, error) {
	pol, err := filter.NewPolicy(allow, deny)
	if err != nil {
		return visibleScan{}, err
	}
	scanner := secretscan.New(secretscan.Options{ScanContent: scanContent})
	var entries []secretscan.Entry
	var files []string
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !pol.AllowPath(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		kind := "blob"
		if d.IsDir() {
			kind = "tree"
		}
		entries = append(entries, secretscan.Entry{Path: rel, Type: kind, Size: int(info.Size())})
		if !d.IsDir() {
			files = append(files, rel)
		}
		return nil
	})
	if walkErr != nil {
		return visibleScan{}, errors.New("workspace could not be scanned")
	}
	findings := scanner.ScanEntries(entries)
	contentCut := false
	if scanContent {
		scanned := 0
		for _, rel := range files {
			if scanned >= maxContentScans {
				contentCut = true
				break
			}
			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				return visibleScan{}, errors.New("workspace could not be scanned")
			}
			if !scanner.ShouldScanContent(rel, len(body)) {
				continue
			}
			scanned++
			findings = append(findings, scanner.ScanContent(rel, body)...)
		}
	}
	return visibleScan{Findings: findings, ContentCut: contentCut}, nil
}

func highRiskViews(findings []secretscan.Finding) []findingView {
	rules := map[string][]string{}
	var paths []string
	for _, finding := range findings {
		if finding.Severity != secretscan.SeverityHigh || finding.Path == "" {
			continue
		}
		if _, ok := rules[finding.Path]; !ok {
			paths = append(paths, finding.Path)
		}
		if finding.Rule != "" && !containsString(rules[finding.Path], finding.Rule) {
			rules[finding.Path] = append(rules[finding.Path], finding.Rule)
		}
	}
	sort.Strings(paths)
	views := make([]findingView, 0, len(paths))
	for _, path := range paths {
		views = append(views, findingView{
			Severity: "high",
			Path:     path,
			Rule:     strings.Join(rules[path], ", "),
		})
	}
	return views
}

func riskFlash(prefix string, views []findingView, contentCut bool) string {
	if len(views) == 0 {
		return prefix
	}
	shown := len(views)
	if shown > maxFlashPaths {
		shown = maxFlashPaths
	}
	paths := make([]string, shown)
	for i := 0; i < shown; i++ {
		paths[i] = views[i].Path
	}
	msg := prefix + ": " + strings.Join(paths, ", ")
	if len(views) > shown {
		msg += fmt.Sprintf(", and %d more", len(views)-shown)
	}
	if contentCut {
		msg += fmt.Sprintf(". Content scan stopped after %d files", maxContentScans)
	}
	return msg
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func (h *handler) rememberScan(id string, views []findingView) {
	report := scanReport{at: time.Now()}
	if len(views) > maxShownFindings {
		report.more = len(views) - maxShownFindings
		views = views[:maxShownFindings]
	}
	report.findings = append([]findingView(nil), views...)
	h.scansMu.Lock()
	defer h.scansMu.Unlock()
	if h.scans == nil {
		h.scans = map[string]scanReport{}
	}
	h.scans[id] = report
}

func (h *handler) forgetScan(id string) {
	h.scansMu.Lock()
	defer h.scansMu.Unlock()
	delete(h.scans, id)
}

func (h *handler) lookupScan(id string) (scanReport, bool) {
	h.scansMu.Lock()
	defer h.scansMu.Unlock()
	report, ok := h.scans[id]
	if !ok {
		return scanReport{}, false
	}
	report.findings = append([]findingView(nil), report.findings...)
	return report, true
}
