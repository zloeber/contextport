package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

type Config struct {
	AppName string
	Server  ServerConfig
	Storage StorageConfig
	Log     LogConfig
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
		Log: LogConfig{Level: slog.LevelInfo},
	}
}

func Load() (Config, error) {
	cfg := Default()

	cfg.Server.ListenAddr = getEnv("CONTEXTPORT_LISTEN_ADDR", cfg.Server.ListenAddr)
	cfg.Storage.DataDir = getEnv("CONTEXTPORT_DATA_DIR", cfg.Storage.DataDir)
	cfg.Storage.DatabasePath = getEnv("CONTEXTPORT_DATABASE_PATH", cfg.Storage.DatabasePath)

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
	return nil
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

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
