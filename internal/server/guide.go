package server

import (
	"encoding/json"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/zloeber/contextport/internal/github"
)

type guideRow struct {
	Name  string
	Count int
	Dir   bool
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || forwardedHTTPS(r.Header.Get("X-Forwarded-Proto")) || cfVisitorHTTPS(r.Header.Get("Cf-Visitor")) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func forwardedHTTPS(value string) bool {
	if value == "" {
		return false
	}
	first := strings.TrimSpace(strings.Split(value, ",")[0])
	return strings.EqualFold(first, "https")
}

func cfVisitorHTTPS(value string) bool {
	if value == "" {
		return false
	}
	var body struct {
		Scheme string `json:"scheme"`
	}
	if err := json.Unmarshal([]byte(value), &body); err != nil {
		return false
	}
	return strings.EqualFold(body.Scheme, "https")
}

func orientationPaths(entries []github.TreeEntry) []string {
	blobs := map[string]struct{}{}
	for _, entry := range entries {
		if entry.Type == "blob" {
			blobs[entry.Path] = struct{}{}
		}
	}
	primary := []string{"README.md", "AGENTS.md", "CLAUDE.md", ".pattern/ROUTER.md"}
	out := make([]string, 0, 4)
	seen := map[string]struct{}{}
	for _, item := range primary {
		if _, ok := blobs[item]; ok {
			out = append(out, item)
			seen[item] = struct{}{}
		}
	}
	extra := make([]string, 0)
	for item := range blobs {
		if _, ok := seen[item]; ok {
			continue
		}
		if architectureDoc(item) {
			extra = append(extra, item)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

func architectureDoc(item string) bool {
	switch item {
	case "docs/architecture.md", "docs/architecture/overview.md", ".pattern/context/architecture.md":
		return true
	}
	if !strings.HasPrefix(item, "docs/") {
		return false
	}
	base := path.Base(item)
	return base == "architecture.md" || base == "overview.md"
}

func guideMap(entries []github.TreeEntry) ([]guideRow, bool) {
	type acc struct {
		count int
		file  bool
	}
	by := map[string]*acc{}
	for _, entry := range entries {
		name := entry.Path
		if i := strings.IndexByte(entry.Path, '/'); i >= 0 {
			name = entry.Path[:i]
		}
		item := by[name]
		if item == nil {
			item = &acc{file: true}
			by[name] = item
		}
		item.count++
		if entry.Path != name || entry.Type != "blob" {
			item.file = false
		}
	}
	dirs := make([]guideRow, 0)
	files := make([]guideRow, 0)
	for name, item := range by {
		row := guideRow{Name: name, Count: item.count, Dir: !item.file}
		if item.file {
			files = append(files, row)
		} else {
			dirs = append(dirs, row)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	rows := append(dirs, files...)
	if len(rows) > 40 {
		return rows[:40], true
	}
	return rows, false
}
