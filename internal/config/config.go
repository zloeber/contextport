package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppName       string
	Server        ServerConfig
	Storage       StorageConfig
	Log           LogConfig
	GitHubToken   string
	OperatorToken string
	Demo          bool
	ScanContent   bool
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
			MaxRequestBytes: 1 << 20,
		},
		Storage: StorageConfig{
			DataDir:      "./data",
			DatabasePath: "./data/contextport.db",
		},
		Log:         LogConfig{Level: slog.LevelInfo},
		ScanContent: true,
	}
}

func (c Config) Loopback() bool {
	return loopbackAddr(c.Server.ListenAddr)
}

func Load() (Config, error) {
	cfg := Default()

	cfg.Server.ListenAddr = getEnv("CONTEXTPORT_LISTEN_ADDR", cfg.Server.ListenAddr)
	cfg.Storage.DataDir = getEnv("CONTEXTPORT_DATA_DIR", cfg.Storage.DataDir)
	cfg.Storage.DatabasePath = getEnv("CONTEXTPORT_DATABASE_PATH", cfg.Storage.DatabasePath)
	cfg.GitHubToken = getEnv("CONTEXTPORT_GITHUB_TOKEN", "")
	cfg.OperatorToken = getEnv("CONTEXTPORT_OPERATOR_TOKEN", "")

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

	return cfg, cfg.Validate()
}

func (c Config) Validate() error {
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
	return nil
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
