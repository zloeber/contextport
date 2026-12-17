package config

import (
	"log/slog"
	"os"
	"path/filepath"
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
	if cfg.Server.MaxRequestBytes != 4194304 {
		t.Fatalf("MaxRequestBytes = %d", cfg.Server.MaxRequestBytes)
	}
	if cfg.Workspace != "" {
		t.Fatalf("Workspace = %q", cfg.Workspace)
	}
	if cfg.MaxFileBytes != 1048576 {
		t.Fatalf("MaxFileBytes = %d", cfg.MaxFileBytes)
	}
	if !cfg.HonorGitignore {
		t.Fatal("HonorGitignore default should be true")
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

func TestDatabasePathFollowsDataDir(t *testing.T) {
	t.Setenv("CONTEXTPORT_DATA_DIR", "/var/contextport-data")
	unsetEnv(t, "CONTEXTPORT_DATABASE_PATH")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Storage.DataDir != "/var/contextport-data" || cfg.Storage.DatabasePath != "/var/contextport-data/contextport.db" {
		t.Fatalf("storage = %+v", cfg.Storage)
	}

	t.Setenv("CONTEXTPORT_DATABASE_PATH", "/var/elsewhere/contextport.db")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Storage.DataDir != "/var/contextport-data" || cfg.Storage.DatabasePath != "/var/elsewhere/contextport.db" {
		t.Fatalf("storage = %+v", cfg.Storage)
	}

	unsetEnv(t, "CONTEXTPORT_DATA_DIR")
	unsetEnv(t, "CONTEXTPORT_DATABASE_PATH")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Storage.DataDir != "./data" || cfg.Storage.DatabasePath != "./data/contextport.db" {
		t.Fatalf("storage = %+v", cfg.Storage)
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, prev)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func TestAllowVCSMetadataWrites(t *testing.T) {
	t.Setenv("CONTEXTPORT_ALLOW_VCS_METADATA_WRITES", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.AllowVCSMetadataWrites {
		t.Fatalf("AllowVCSMetadataWrites = false")
	}
	t.Setenv("CONTEXTPORT_ALLOW_VCS_METADATA_WRITES", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.AllowVCSMetadataWrites {
		t.Fatalf("AllowVCSMetadataWrites stayed on")
	}
	t.Setenv("CONTEXTPORT_ALLOW_VCS_METADATA_WRITES", "maybe")
	if _, err := Load(); err == nil {
		t.Fatalf("expected invalid boolean to fail")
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

func TestWorkspaceEmptyStaysEmpty(t *testing.T) {
	t.Setenv("CONTEXTPORT_WORKSPACE", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspace != "" {
		t.Fatalf("Workspace = %q", cfg.Workspace)
	}
}

func TestWorkspaceRelativeBecomesAbsolute(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CONTEXTPORT_WORKSPACE", "repo")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "repo")
	if cfg.Workspace != want {
		t.Fatalf("Workspace = %q, want %q", cfg.Workspace, want)
	}
}

func TestWorkspaceAbsoluteIsStored(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONTEXTPORT_WORKSPACE", dir)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspace != dir {
		t.Fatalf("Workspace = %q, want %q", cfg.Workspace, dir)
	}
}

func TestWorkspaceAbsFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory mode")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Errorf("restore mode: %v", err)
		}
	})
	t.Setenv("CONTEXTPORT_WORKSPACE", "repo")
	if _, err := Load(); err == nil {
		t.Fatal("expected filepath.Abs error from Validate")
	}
}

func TestMaxFileBytesOverrideAndValidation(t *testing.T) {
	t.Setenv("CONTEXTPORT_MAX_FILE_BYTES", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxFileBytes != 1048576 {
		t.Fatalf("empty MaxFileBytes = %d", cfg.MaxFileBytes)
	}

	t.Setenv("CONTEXTPORT_MAX_FILE_BYTES", "4096")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxFileBytes != 4096 {
		t.Fatalf("MaxFileBytes = %d", cfg.MaxFileBytes)
	}

	t.Setenv("CONTEXTPORT_MAX_FILE_BYTES", "0")
	if _, err := Load(); err == nil {
		t.Fatal("expected zero max file bytes to fail")
	}
	t.Setenv("CONTEXTPORT_MAX_FILE_BYTES", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("expected negative max file bytes to fail")
	}
	t.Setenv("CONTEXTPORT_MAX_FILE_BYTES", "nope")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid max file bytes to fail")
	}
}

func TestHonorGitignoreParsed(t *testing.T) {
	t.Setenv("CONTEXTPORT_HONOR_GITIGNORE", "off")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HonorGitignore {
		t.Fatal("expected HonorGitignore false")
	}

	t.Setenv("CONTEXTPORT_HONOR_GITIGNORE", "yes")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HonorGitignore {
		t.Fatal("expected HonorGitignore true")
	}

	t.Setenv("CONTEXTPORT_HONOR_GITIGNORE", "maybe")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid boolean to fail")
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
