package config

import (
	"log/slog"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Server.ListenAddr != "127.0.0.1:8080" {
		t.Fatalf("unexpected default listen addr: %s", cfg.Server.ListenAddr)
	}
}

func TestLoadOverrideAndValidation(t *testing.T) {
	t.Setenv("CONTEXTPORT_LISTEN_ADDR", "127.0.0.1:9090")
	t.Setenv("CONTEXTPORT_DATA_DIR", "/tmp/contextport-data")
	t.Setenv("CONTEXTPORT_DATABASE_PATH", "/tmp/contextport-data/contextport.db")
	t.Setenv("CONTEXTPORT_LOG_LEVEL", "debug")
	t.Setenv("CONTEXTPORT_MAX_REQUEST_BYTES", "2048")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Server.ListenAddr != "127.0.0.1:9090" {
		t.Fatalf("unexpected listen addr: %s", cfg.Server.ListenAddr)
	}
	if cfg.Log.Level != slog.LevelDebug {
		t.Fatalf("unexpected log level: %v", cfg.Log.Level)
	}
	if cfg.Server.MaxRequestBytes != 2048 {
		t.Fatalf("unexpected max bytes: %d", cfg.Server.MaxRequestBytes)
	}
}

func TestInvalidLogLevel(t *testing.T) {
	t.Setenv("CONTEXTPORT_LOG_LEVEL", "verbose")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid log level")
	}
}

func TestOperatorTokenRequiredOffLoopback(t *testing.T) {
	t.Setenv("CONTEXTPORT_LISTEN_ADDR", "0.0.0.0:8080")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when operator token is missing")
	}

	t.Setenv("CONTEXTPORT_OPERATOR_TOKEN", "desk-token")
	t.Setenv("CONTEXTPORT_DEMO", "yes")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Demo || cfg.OperatorToken != "desk-token" || cfg.Loopback() {
		t.Fatalf("config = %#v", cfg)
	}
}
