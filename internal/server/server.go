package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/tunnel"
	webassets "github.com/zloeber/contextport/web"
)

type Dependencies struct {
	Store    *store.Store
	Hub      *publish.Service
	Sessions *session.Manager
	Tunnel   *tunnel.Controller
}

type statusResponse struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Version   string `json:"version"`
	Timestamp string `json:"timestamp"`
}

type handler struct {
	cfg      config.Config
	logger   *slog.Logger
	version  string
	store    *store.Store
	hub      *publish.Service
	sessions *session.Manager
	tmpl     *webassets.Templates
	limit    *limiter
	tunnel   *tunnel.Controller
	links    linkGate
}

func NewHandler(cfg config.Config, logger *slog.Logger, version string, deps Dependencies) http.Handler {
	return newBaseHandler(cfg, logger, version, deps).operatorHandler()
}

func (h *handler) operatorHandler() http.Handler {
	mux := http.NewServeMux()
	registerStatic(mux)
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	mux.HandleFunc("GET /api/v1/health", h.apiHealth)
	mux.HandleFunc("GET /login", h.loginGet)
	mux.HandleFunc("POST /login", h.loginPost)
	mux.HandleFunc("POST /logout", h.logout)
	mux.HandleFunc("GET /{$}", h.dashboard)
	mux.HandleFunc("POST /repos", h.createRepo)
	mux.HandleFunc("POST /repos/{id}/scan", h.scanRepo)
	mux.HandleFunc("POST /repos/{id}/delete", h.deleteRepo)
	mux.HandleFunc("POST /publications", h.createPublication)
	mux.HandleFunc("POST /publications/{id}/revoke", h.revoke)
	if h.cfg.Tunnel.Mode != config.TunnelOff {
		mux.HandleFunc("POST /tunnel/start", h.tunnelStart)
		mux.HandleFunc("POST /tunnel/stop", h.tunnelStop)
	}
	registerGuest(mux, h)
	registerWorkspaceAPI(mux, h)
	return wrap(h.cfg, h.logger, mux)
}

// NewGuestHandler serves the public tunnel listener. It has guest pages and static files only.
func NewGuestHandler(cfg config.Config, logger *slog.Logger, version string, deps Dependencies) http.Handler {
	h := newBaseHandler(cfg, logger, version, deps)
	mux := http.NewServeMux()
	registerStatic(mux)
	registerGuest(mux, h)
	registerWorkspaceAPI(mux, h)
	return wrap(cfg, logger, mux)
}

func newBaseHandler(cfg config.Config, logger *slog.Logger, version string, deps Dependencies) *handler {
	tmpl, err := webassets.ParseTemplates()
	if err != nil {
		panic(err)
	}
	return &handler{
		cfg:      cfg,
		logger:   logger,
		version:  version,
		store:    deps.Store,
		hub:      deps.Hub,
		sessions: deps.Sessions,
		tmpl:     tmpl,
		limit:    newLimiter(),
		tunnel:   deps.Tunnel,
	}
}

func registerStatic(mux *http.ServeMux) {
	static := http.StripPrefix("/static/", http.FileServer(http.FS(webassets.Static())))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		static.ServeHTTP(w, r)
	}))
}

func registerGuest(mux *http.ServeMux, h *handler) {
	mux.HandleFunc("GET /s/{token}", h.guestRedirect)
	mux.HandleFunc("GET /s/{token}/{$}", h.guestGuide)
	mux.HandleFunc("GET /s/{token}/browse", h.guestPage)
	mux.HandleFunc("GET /s/{token}/browse/", h.guestPage)
	mux.HandleFunc("GET /s/{token}/api/tree", h.guestTree)
	mux.HandleFunc("GET /s/{token}/api/blob", h.guestBlob)
	mux.HandleFunc("GET /s/{token}/api/commits", h.guestCommits)
}

func wrap(cfg config.Config, logger *slog.Logger, mux http.Handler) http.Handler {
	wrapped := withRecover(logger, mux)
	wrapped = withRequestLimits(cfg.Server.MaxRequestBytes, wrapped)
	wrapped = withSecurityHeaders(wrapped)
	wrapped = withAccessLog(logger, wrapped)
	return wrapped
}

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

func (h *handler) readyz(w http.ResponseWriter, r *http.Request) {
	if h.store == nil || h.store.Ping(r.Context()) != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ready"))
}

func (h *handler) apiHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusResponse{
		Name:      h.cfg.AppName,
		Status:    "ok",
		Version:   h.version,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func withAccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		logger.Info("http_request", "method", r.Method, "path", redactPath(r.URL.Path), "duration_ms", time.Since(start).Milliseconds())
	})
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func withRequestLimits(maxRequestBytes int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func withRecover(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("panic recovered", "error", rec)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
