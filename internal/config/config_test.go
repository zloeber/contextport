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

func TestTunnelDefaultsOff(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Mode != TunnelOff || cfg.Tunnel.ListenAddr != "127.0.0.1:8081" {
		t.Fatalf("tunnel = %#v", cfg.Tunnel)
	}
}

func TestTunnelQuickRequiresDistinctLoopback(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "quick")
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "127.0.0.1:8080")
	if _, err := Load(); err == nil {
		t.Fatal("expected guest listen to differ from the main listen address")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "0.0.0.0:8081")
	if _, err := Load(); err == nil {
		t.Fatal("expected loopback guest listen")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "127.0.0.1:8081")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Mode != TunnelQuick {
		t.Fatalf("mode = %s", cfg.Tunnel.Mode)
	}
}

func TestTunnelNamedRequiresTokenAndHostname(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "named")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing token and hostname to fail")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_TOKEN", "secret-token")
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "https://tunnel.example.com/path")
	if _, err := Load(); err == nil {
		t.Fatal("expected hostname with a scheme and path to fail")
	}
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "tunnel.example.com")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel.Hostname != "tunnel.example.com" || cfg.Tunnel.Token != "secret-token" {
		t.Fatalf("tunnel = %#v", cfg.Tunnel)
	}
}

func TestTunnelModeRejectsEmpty(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected empty tunnel mode to fail")
	}
}

func TestTunnelOffIgnoresUnusedSettings(t *testing.T) {
	t.Setenv("CONTEXTPORT_TUNNEL", "off")
	t.Setenv("CONTEXTPORT_TUNNEL_HOSTNAME", "https://nope")
	t.Setenv("CONTEXTPORT_TUNNEL_LISTEN", "0.0.0.0:1")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}

func TestGitHubTokenDefaultsToGitHubToken(t *testing.T) {
	t.Setenv("CONTEXTPORT_GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "env-token")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GitHubToken != "env-token" {
		t.Fatalf("GitHubToken = %q", cfg.GitHubToken)
	}
}

func TestContextPortGitHubTokenOverridesGitHubToken(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "env-token")
	t.Setenv("CONTEXTPORT_GITHUB_TOKEN", "app-token")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GitHubToken != "app-token" {
		t.Fatalf("GitHubToken = %q", cfg.GitHubToken)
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
