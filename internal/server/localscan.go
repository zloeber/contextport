package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/secretscan"
)

const maxContentScans = 40

// highRiskVisible reports whether the operator policy still exposes a high-severity path or blob.
// Denied paths are not read. The error text does not include root.
func highRiskVisible(root, allow, deny string, scanContent bool) (bool, error) {
	pol, err := filter.NewPolicy(allow, deny)
	if err != nil {
		return false, err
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
		return false, errors.New("workspace could not be scanned")
	}
	findings := scanner.ScanEntries(entries)
	if scanContent {
		scanned := 0
		for _, rel := range files {
			if scanned >= maxContentScans {
				break
			}
			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				return false, errors.New("workspace could not be scanned")
			}
			if !scanner.ShouldScanContent(rel, len(body)) {
				continue
			}
			scanned++
			findings = append(findings, scanner.ScanContent(rel, body)...)
		}
	}
	for _, finding := range findings {
		if finding.Severity == secretscan.SeverityHigh {
			return true, nil
		}
	}
	return false, nil
}
