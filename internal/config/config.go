package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type TunnelMode string

const (
	TunnelOff   TunnelMode = "off"
	TunnelQuick TunnelMode = "quick"
	TunnelNamed TunnelMode = "named"
)

type TunnelConfig struct {
	Mode       TunnelMode
	Token      string
	Hostname   string
	ListenAddr string
}

type Config struct {
	AppName                string
	Server                 ServerConfig
	Storage                StorageConfig
	Log                    LogConfig
	Tunnel                 TunnelConfig
	Workspace              string
	MaxFileBytes           int64
	HonorGitignore         bool
	OperatorToken          string
	Demo                   bool
	ScanContent            bool
	AllowVCSMetadataWrites bool
}

type ServerConfig struct {
	ListenAddr      string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
	MaxRequestBytes int64
}

type StorageConfig struct {
	DataDir      string
	DatabasePath string
}

type LogConfig struct {
	Level slog.Level
}

func Default() Config {
	return Config{
		AppName: "contextport",
		Server: ServerConfig{
			ListenAddr:      "127.0.0.1:8080",
			ReadTimeout:     10 * time.Second,
			WriteTimeout:    30 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 10 * time.Second,
			MaxRequestBytes: 4 << 20,
		},
		Storage: StorageConfig{
			DataDir:      "./data",
			DatabasePath: "./data/contextport.db",
		},
		Log: LogConfig{Level: slog.LevelInfo},
		Tunnel: TunnelConfig{
			Mode:       TunnelOff,
			ListenAddr: "127.0.0.1:8081",
		},
		ScanContent:    true,
		MaxFileBytes:   1048576,
		HonorGitignore: true,
	}
}

func (c Config) Loopback() bool {
	return loopbackAddr(c.Server.ListenAddr)
}

func Load() (Config, error) {
	cfg := Default()

	cfg.Server.ListenAddr = getEnv("CONTEXTPORT_LISTEN_ADDR", cfg.Server.ListenAddr)
	if dataDir, ok := os.LookupEnv("CONTEXTPORT_DATA_DIR"); ok {
		cfg.Storage.DataDir = dataDir
	}
	if dbPath, ok := os.LookupEnv("CONTEXTPORT_DATABASE_PATH"); ok {
		cfg.Storage.DatabasePath = dbPath
	} else if _, ok := os.LookupEnv("CONTEXTPORT_DATA_DIR"); ok {
		cfg.Storage.DatabasePath = filepath.Join(cfg.Storage.DataDir, "contextport.db")
	}
	cfg.Workspace = getEnv("CONTEXTPORT_WORKSPACE", cfg.Workspace)
	cfg.OperatorToken = getEnv("CONTEXTPORT_OPERATOR_TOKEN", "")
	cfg.Tunnel.Mode = TunnelMode(strings.ToLower(strings.TrimSpace(getEnv("CONTEXTPORT_TUNNEL", string(cfg.Tunnel.Mode)))))
	cfg.Tunnel.Token = getEnv("CONTEXTPORT_TUNNEL_TOKEN", "")
	cfg.Tunnel.Hostname = getEnv("CONTEXTPORT_TUNNEL_HOSTNAME", "")
	cfg.Tunnel.ListenAddr = getEnv("CONTEXTPORT_TUNNEL_LISTEN", cfg.Tunnel.ListenAddr)

	if lvl := getEnv("CONTEXTPORT_LOG_LEVEL", ""); lvl != "" {
		parsed, err := parseLogLevel(lvl)
		if err != nil {
			return Config{}, err
		}
		cfg.Log.Level = parsed
	}

	if v := getEnv("CONTEXTPORT_MAX_REQUEST_BYTES", ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_MAX_REQUEST_BYTES: %w", err)
		}
		cfg.Server.MaxRequestBytes = n
	}
	if v := getEnv("CONTEXTPORT_MAX_FILE_BYTES", ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_MAX_FILE_BYTES: %w", err)
		}
		cfg.MaxFileBytes = n
	}
	if v := getEnv("CONTEXTPORT_DEMO", ""); v != "" {
		parsed, err := parseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_DEMO: %w", err)
		}
		cfg.Demo = parsed
	}
	if v := getEnv("CONTEXTPORT_SCAN_CONTENT", ""); v != "" {
		parsed, err := parseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_SCAN_CONTENT: %w", err)
		}
		cfg.ScanContent = parsed
	}
	if v := getEnv("CONTEXTPORT_ALLOW_VCS_METADATA_WRITES", ""); v != "" {
		parsed, err := parseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_ALLOW_VCS_METADATA_WRITES: %w", err)
		}
		cfg.AllowVCSMetadataWrites = parsed
	}
	if v := getEnv("CONTEXTPORT_HONOR_GITIGNORE", ""); v != "" {
		parsed, err := parseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("parse CONTEXTPORT_HONOR_GITIGNORE: %w", err)
		}
		cfg.HonorGitignore = parsed
	}

	return cfg, cfg.Validate()
}

func (c *Config) Validate() error {
	if c.Workspace != "" {
		abs, err := filepath.Abs(c.Workspace)
		if err != nil {
			return err
		}
		c.Workspace = abs
	}
	if c.MaxFileBytes <= 0 {
		return fmt.Errorf("CONTEXTPORT_MAX_FILE_BYTES must be positive")
	}
	if c.Server.ListenAddr == "" {
		return fmt.Errorf("server.listen_addr cannot be empty")
	}
	if c.Server.ReadTimeout <= 0 || c.Server.WriteTimeout <= 0 || c.Server.IdleTimeout <= 0 || c.Server.ShutdownTimeout <= 0 {
		return fmt.Errorf("server timeouts must be positive")
	}
	if c.Server.MaxRequestBytes <= 0 {
		return fmt.Errorf("server.max_request_bytes must be positive")
	}
	if c.Storage.DataDir == "" || c.Storage.DatabasePath == "" {
		return fmt.Errorf("storage paths cannot be empty")
	}
	if c.OperatorToken == "" && !c.Loopback() {
		return fmt.Errorf("CONTEXTPORT_OPERATOR_TOKEN is required when listen address is not loopback")
	}
	switch c.Tunnel.Mode {
	case TunnelOff:
	case TunnelQuick, TunnelNamed:
		if c.Tunnel.ListenAddr == "" || !loopbackAddr(c.Tunnel.ListenAddr) {
			return fmt.Errorf("CONTEXTPORT_TUNNEL_LISTEN must be a loopback address")
		}
		if sameListen(c.Tunnel.ListenAddr, c.Server.ListenAddr) {
			return fmt.Errorf("CONTEXTPORT_TUNNEL_LISTEN must differ from the main listen address")
		}
		if c.Tunnel.Mode == TunnelNamed {
			if strings.TrimSpace(c.Tunnel.Token) == "" {
				return fmt.Errorf("CONTEXTPORT_TUNNEL_TOKEN is required when tunnel mode is named")
			}
			if !validTunnelHostname(c.Tunnel.Hostname) {
				return fmt.Errorf("CONTEXTPORT_TUNNEL_HOSTNAME must be a DNS name")
			}
		}
	default:
		return fmt.Errorf("invalid CONTEXTPORT_TUNNEL %q", c.Tunnel.Mode)
	}
	return nil
}

func sameListen(a, b string) bool {
	ah, ap, aerr := net.SplitHostPort(a)
	bh, bp, berr := net.SplitHostPort(b)
	if aerr != nil || berr != nil {
		return a == b
	}
	return strings.EqualFold(ah, bh) && ap == bp
}

var tunnelHostname = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`)

func validTunnelHostname(host string) bool {
	if strings.Contains(host, "://") || strings.ContainsAny(host, "/:@ ") || net.ParseIP(host) != nil {
		return false
	}
	return tunnelHostname.MatchString(host)
}

func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func parseLogLevel(level string) (slog.Level, error) {
	switch level {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid CONTEXTPORT_LOG_LEVEL %q", level)
	}
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", value)
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
