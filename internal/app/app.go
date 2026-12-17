package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/demo"
	"github.com/zloeber/contextport/internal/filter"
	"github.com/zloeber/contextport/internal/server"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
	"github.com/zloeber/contextport/internal/tunnel"
	"github.com/zloeber/contextport/internal/workspace"
)

type App struct {
	cfg         config.Config
	logger      *slog.Logger
	httpServer  *http.Server
	guestServer *http.Server
	tunnels     *tunnel.Controller
	store       *store.Store
	demoRoot    string
}

func New(cfg config.Config, logger *slog.Logger, version string) (*App, error) {
	if !cfg.Demo && cfg.Workspace != "" {
		if err := acceptWorkspace(cfg.Workspace, cfg.Storage.DataDir, cfg.Storage.DatabasePath); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(cfg.Storage.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	st, err := store.Open(cfg.Storage.DatabasePath)
	if err != nil {
		return nil, err
	}

	var demoRoot string
	if cfg.Demo {
		dir, err := demo.Materialize(context.Background())
		if err != nil {
			_ = st.Close()
			return nil, err
		}
		if err := acceptWorkspace(dir, cfg.Storage.DataDir, cfg.Storage.DatabasePath); err != nil {
			_ = os.RemoveAll(dir)
			_ = st.Close()
			return nil, err
		}
		if _, err := registerWorkspace(context.Background(), st, demo.Name, dir, cfg.HonorGitignore, cfg.MaxFileBytes, "", filter.DefaultDeny, true); err != nil {
			_ = os.RemoveAll(dir)
			_ = st.Close()
			return nil, err
		}
		demoRoot = dir
		logger.Info("demo workspace enabled", "name", demo.Name)
	} else if cfg.Workspace != "" {
		name := filepath.Base(cfg.Workspace)
		if _, err := registerWorkspace(context.Background(), st, name, cfg.Workspace, cfg.HonorGitignore, cfg.MaxFileBytes, "", filter.DefaultDeny, false); err != nil {
			_ = st.Close()
			return nil, err
		}
		logger.Info("workspace enabled", "name", name)
	}

	var key []byte
	if cfg.OperatorToken != "" {
		key = session.KeyFromOperatorToken(cfg.OperatorToken)
	} else {
		key, err = session.RandomKey()
		if err != nil {
			if demoRoot != "" {
				_ = os.RemoveAll(demoRoot)
			}
			_ = st.Close()
			return nil, err
		}
	}

	var ctrl *tunnel.Controller
	if cfg.Tunnel.Mode != config.TunnelOff {
		ctrl = tunnel.NewController(cfg.Tunnel, guestOrigin(cfg.Tunnel.ListenAddr), nil)
	}
	deps := server.Dependencies{
		Store:    st,
		Sessions: session.New(key),
		Tunnel:   ctrl,
	}
	app := &App{
		cfg:      cfg,
		logger:   logger,
		store:    st,
		demoRoot: demoRoot,
		tunnels:  ctrl,
		httpServer: &http.Server{
			Addr:         cfg.Server.ListenAddr,
			Handler:      server.NewHandler(cfg, logger, version, deps),
			ReadTimeout:  cfg.Server.ReadTimeout,
			WriteTimeout: cfg.Server.WriteTimeout,
			IdleTimeout:  cfg.Server.IdleTimeout,
		},
	}
	if ctrl != nil {
		app.guestServer = &http.Server{
			Addr:         cfg.Tunnel.ListenAddr,
			Handler:      server.NewGuestHandler(cfg, logger, version, deps),
			ReadTimeout:  cfg.Server.ReadTimeout,
			WriteTimeout: cfg.Server.WriteTimeout,
			IdleTimeout:  cfg.Server.IdleTimeout,
		}
	}
	return app, nil
}

// registerWorkspace returns the workspace for root. An existing row with the same
// root_path is reused. When dropMissing is set, rows whose directory is gone are
// deleted first. A row whose directory still exists is kept.
func registerWorkspace(ctx context.Context, st *store.Store, name, root string, honorGitignore bool, maxFileBytes int64, allow, deny string, dropMissing bool) (store.Workspace, error) {
	if dropMissing {
		if err := dropMissingWorkspaceRoots(ctx, st); err != nil {
			return store.Workspace{}, err
		}
	}
	existing, err := st.FindWorkspaceByRoot(ctx, root)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.Workspace{}, err
	}
	return st.CreateWorkspace(ctx, name, root, honorGitignore, maxFileBytes, allow, deny)
}

func dropMissingWorkspaceRoots(ctx context.Context, st *store.Store) error {
	rows, err := st.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, ws := range rows {
		if _, err := os.Stat(ws.RootPath); err == nil || !os.IsNotExist(err) {
			continue
		}
		if err := st.DeleteWorkspace(ctx, ws.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

func acceptWorkspace(root, dataDir, databasePath string) error {
	if _, err := workspace.Inspect(context.Background(), root); err != nil {
		return err
	}
	return workspace.DataOutside(root, dataDir, databasePath)
}

func guestOrigin(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	return "http://" + net.JoinHostPort(host, port)
}

func (a *App) Run(ctx context.Context) error {
	defer func() {
		_ = a.store.Close()
		if a.demoRoot != "" {
			_ = os.RemoveAll(a.demoRoot)
		}
	}()
	a.listenGuest()
	errCh := make(chan error, 1)
	go func() {
		a.logger.Info("starting HTTP server", "listen_addr", a.cfg.Server.ListenAddr)
		if err := a.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server failed: %w", err)
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		a.logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), a.cfg.Server.ShutdownTimeout)
		defer cancel()
		if a.tunnels != nil {
			a.tunnels.Stop()
		}
		if a.guestServer != nil {
			_ = a.guestServer.Shutdown(shutdownCtx)
		}
		return a.httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func (a *App) listenGuest() {
	if a.guestServer == nil {
		return
	}
	ln, err := net.Listen("tcp", a.guestServer.Addr)
	if err != nil {
		a.logger.Error("guest listener failed", "error", err)
		a.tunnels.Fail(tunnel.ErrGuestBind)
		return
	}
	go func() {
		if err := a.guestServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.logger.Error("guest server failed", "error", err)
		}
	}()
	go func() {
		_ = a.tunnels.Start(context.Background())
	}()
}
