package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/zloeber/contextport/internal/config"
	"github.com/zloeber/contextport/internal/github"
	"github.com/zloeber/contextport/internal/publish"
	"github.com/zloeber/contextport/internal/secretscan"
	"github.com/zloeber/contextport/internal/server"
	"github.com/zloeber/contextport/internal/session"
	"github.com/zloeber/contextport/internal/store"
)

type App struct {
	cfg        config.Config
	logger     *slog.Logger
	httpServer *http.Server
	store      *store.Store
}

func New(cfg config.Config, logger *slog.Logger, version string) (*App, error) {
	if err := os.MkdirAll(cfg.Storage.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	st, err := store.Open(cfg.Storage.DatabasePath)
	if err != nil {
		return nil, err
	}

	var source publish.Source
	if cfg.Demo {
		source = github.NewDemo()
		logger.Info("demo repository enabled", "repository", github.DemoOwner+"/"+github.DemoName)
	} else {
		source = github.NewClient(cfg.GitHubToken)
	}
	hub := publish.New(st, source, secretscan.New(secretscan.Options{ScanContent: cfg.ScanContent}), cfg.ScanContent)

	var key []byte
	if cfg.OperatorToken != "" {
		key = session.KeyFromOperatorToken(cfg.OperatorToken)
	} else {
		key, err = session.RandomKey()
		if err != nil {
			_ = st.Close()
			return nil, err
		}
	}

	handler := server.NewHandler(cfg, logger, version, server.Dependencies{
		Store:    st,
		Hub:      hub,
		Sessions: session.New(key),
	})
	return &App{
		cfg:    cfg,
		logger: logger,
		store:  st,
		httpServer: &http.Server{
			Addr:         cfg.Server.ListenAddr,
			Handler:      handler,
			ReadTimeout:  cfg.Server.ReadTimeout,
			WriteTimeout: cfg.Server.WriteTimeout,
			IdleTimeout:  cfg.Server.IdleTimeout,
		},
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	defer func() { _ = a.store.Close() }()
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
		return a.httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}
