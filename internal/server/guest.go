package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/store"
)

type guestPage struct {
	Repo    string
	Branch  string
	Expires string
	API     string
}

type treeItem struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

type blobResponse struct {
	Path     string `json:"path"`
	Size     int    `json:"size"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"too_large"`
	Content  string `json:"content,omitempty"`
}

type commitResponse struct {
	SHA     string `json:"sha"`
	Message string `json:"message"`
	Author  string `json:"author"`
	Date    string `json:"date"`
}

func (h *handler) guestRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/s/"+r.PathValue("token")+"/", http.StatusSeeOther)
}

func (h *handler) guestPage(w http.ResponseWriter, r *http.Request) {
	pub, repo, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	h.render(w, "guest", guestPage{
		Repo:    repo.Owner + "/" + repo.Name,
		Branch:  repo.Branch,
		Expires: pub.ExpiresAt.Format("02 Jan 2006 15:04 UTC"),
		API:     "/s/" + r.PathValue("token") + "/api",
	})
}

func (h *handler) guestTree(w http.ResponseWriter, r *http.Request) {
	pub, repo, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	tree, err := h.hub.VisibleTree(r.Context(), repo)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "repository could not be read"})
		return
	}
	items := make([]treeItem, 0, len(tree.Tree))
	for _, entry := range tree.Tree {
		items = append(items, treeItem{Path: entry.Path, Type: entry.Type, Size: entry.Size})
	}
	h.hub.Record(r.Context(), pub.ID, "tree", "", r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]any{"entries": items})
}

func (h *handler) guestBlob(w http.ResponseWriter, r *http.Request) {
	pub, repo, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	filePath := r.URL.Query().Get("path")
	file, err := h.hub.ReadFile(r.Context(), repo, filePath)
	if errors.Is(err, publish.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "file could not be read"})
		return
	}
	h.hub.Record(r.Context(), pub.ID, "view", file.Path, r.RemoteAddr)
	writeJSON(w, http.StatusOK, blobResponse{
		Path:     file.Path,
		Size:     file.Size,
		Binary:   file.Binary,
		TooLarge: file.TooLarge,
		Content:  file.Content,
	})
}

func (h *handler) guestCommits(w http.ResponseWriter, r *http.Request) {
	pub, repo, ok := h.resolveGuest(w, r)
	if !ok {
		return
	}
	commits, err := h.hub.Commits(r.Context(), repo)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "commits could not be read"})
		return
	}
	out := make([]commitResponse, 0, len(commits))
	for _, commit := range commits {
		message := commit.Commit.Message
		if i := strings.IndexByte(message, '\n'); i >= 0 {
			message = message[:i]
		}
		sha := commit.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		out = append(out, commitResponse{
			SHA:     sha,
			Message: message,
			Author:  commit.Commit.Author.Name,
			Date:    commit.Commit.Author.Date,
		})
	}
	h.hub.Record(r.Context(), pub.ID, "commits", "", r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]any{"commits": out})
}

func (h *handler) resolveGuest(w http.ResponseWriter, r *http.Request) (store.Publication, store.Repository, bool) {
	if h.hub == nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return store.Publication{}, store.Repository{}, false
	}
	pub, repo, err := h.hub.Resolve(r.Context(), r.PathValue("token"))
	if err != nil {
		if !h.limit.allow(clientKey(r), 30, time.Minute) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return store.Publication{}, store.Repository{}, false
		}
		http.NotFound(w, r)
		return store.Publication{}, store.Repository{}, false
	}
	return pub, repo, true
}
