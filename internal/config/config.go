// Package config loads application configuration from environment variables.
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
	GRPCPort int // Reserved for future use; no gRPC server is started yet.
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
		DevMode:              envBool("FOUNDRY_DEV_MODE", false),
		DatabaseURL:          envStr("FOUNDRY_DATABASE_URL", "foundry.db"),
		OTLPEndpoint:         envStr("FOUNDRY_OTLP_ENDPOINT", ""),
		ShutdownTimeout:      envDuration("FOUNDRY_SHUTDOWN_TIMEOUT", 30*time.Second),
		InferenceWorkers:     envInt("FOUNDRY_INFERENCE_WORKERS", 2),
		IOWorkers:            envInt("FOUNDRY_IO_WORKERS", 4),
		CPUWorkers:           envInt("FOUNDRY_CPU_WORKERS", 2),
		HumanApprovalWorkers: envInt("FOUNDRY_HUMAN_APPROVAL_WORKERS", 1),
		LogLevel:             envStr("FOUNDRY_LOG_LEVEL", "info"),
	}
	cfg.validate()
	return cfg
}

// validate clamps configuration values to safe bounds.
func (c *Config) validate() {
	if c.HTTPPort < 1 || c.HTTPPort > 65535 {
		slog.Warn("invalid HTTP port, using default", slog.Int("port", c.HTTPPort))
		c.HTTPPort = 8080
	}
	if c.GRPCPort < 1 || c.GRPCPort > 65535 {
		slog.Warn("invalid gRPC port, using default", slog.Int("port", c.GRPCPort))
		c.GRPCPort = 9090
	}
	clampWorkers := func(name string, val *int, def int) {
		if *val < 1 || *val > 1000 {
			slog.Warn("invalid worker count, using default",
				slog.String("pool", name), slog.Int("value", *val))
			*val = def
		}
	}
	clampWorkers("inference", &c.InferenceWorkers, 2)
	clampWorkers("io", &c.IOWorkers, 4)
	clampWorkers("cpu", &c.CPUWorkers, 2)
	clampWorkers("human_approval", &c.HumanApprovalWorkers, 1)
	if c.ShutdownTimeout < time.Second || c.ShutdownTimeout > 5*time.Minute {
		slog.Warn("invalid shutdown timeout, using default",
			slog.String("value", c.ShutdownTimeout.String()))
		c.ShutdownTimeout = 30 * time.Second
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		slog.Warn("invalid log level, using default",
			slog.String("value", c.LogLevel))
		c.LogLevel = "info"
	}
}

// envStr returns the value of the environment variable key, or def if unset/empty.
func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envInt returns the integer value of the environment variable key, or def if unset/empty.
// Logs a warning and returns def if the value cannot be parsed as an integer.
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

// envBool returns the boolean value of the environment variable key, or def if unset/empty.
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

// envDuration returns the duration value of the environment variable key, or def if unset/empty.
// Logs a warning and returns def if the value cannot be parsed as a duration.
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
