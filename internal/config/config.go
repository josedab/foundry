package config

import (
	"log/slog"
	"os"
	"strconv"
	"time"
)

// Config holds application configuration.
type Config struct {
	HTTPPort             int
	GRPCPort             int
	DevMode              bool
	DatabaseURL          string
	OTLPEndpoint         string
	ShutdownTimeout      time.Duration
	InferenceWorkers     int
	IOWorkers            int
	CPUWorkers           int
	HumanApprovalWorkers int
	LogLevel             string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	cfg := &Config{
		HTTPPort:             envInt("FOUNDRY_HTTP_PORT", 8080),
		GRPCPort:             envInt("FOUNDRY_GRPC_PORT", 9090),
		DevMode:              envBool("FOUNDRY_DEV_MODE", true),
		DatabaseURL:          envStr("FOUNDRY_DATABASE_URL", "foundry.db"),
		OTLPEndpoint:         envStr("FOUNDRY_OTLP_ENDPOINT", ""),
		ShutdownTimeout:      envDuration("FOUNDRY_SHUTDOWN_TIMEOUT", 30*time.Second),
		InferenceWorkers:     envInt("FOUNDRY_INFERENCE_WORKERS", 2),
		IOWorkers:            envInt("FOUNDRY_IO_WORKERS", 4),
		CPUWorkers:           envInt("FOUNDRY_CPU_WORKERS", 2),
		HumanApprovalWorkers: envInt("FOUNDRY_HUMAN_APPROVAL_WORKERS", 1),
		LogLevel:             envStr("FOUNDRY_LOG_LEVEL", "info"),
	}
	return cfg
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		slog.Warn("invalid integer for env var, using default",
			slog.String("key", key), slog.String("value", v), slog.Int("default", def))
	}
	return def
}

func envBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
		slog.Warn("invalid boolean for env var, using default",
			slog.String("key", key), slog.String("value", v), slog.Bool("default", def))
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		slog.Warn("invalid duration for env var, using default",
			slog.String("key", key), slog.String("value", v), slog.String("default", def.String()))
	}
	return def
}
