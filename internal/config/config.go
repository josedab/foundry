// Package config loads application configuration from environment variables.
package config

import (
	"fmt"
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
// Returns an error if any set environment variable contains an unparseable value.
func Load() (*Config, error) {
	var errs []error
	cfg := &Config{
		DatabaseURL:  envStr("FOUNDRY_DATABASE_URL", "foundry.db"),
		OTLPEndpoint: envStr("FOUNDRY_OTLP_ENDPOINT", ""),
		LogLevel:     envStr("FOUNDRY_LOG_LEVEL", "info"),
	}

	var err error
	if cfg.HTTPPort, err = envInt("FOUNDRY_HTTP_PORT", 8080); err != nil {
		errs = append(errs, err)
	}
	if cfg.GRPCPort, err = envInt("FOUNDRY_GRPC_PORT", 9090); err != nil {
		errs = append(errs, err)
	}
	if cfg.DevMode, err = envBool("FOUNDRY_DEV_MODE", false); err != nil {
		errs = append(errs, err)
	}
	if cfg.ShutdownTimeout, err = envDuration("FOUNDRY_SHUTDOWN_TIMEOUT", 30*time.Second); err != nil {
		errs = append(errs, err)
	}
	if cfg.InferenceWorkers, err = envInt("FOUNDRY_INFERENCE_WORKERS", 2); err != nil {
		errs = append(errs, err)
	}
	if cfg.IOWorkers, err = envInt("FOUNDRY_IO_WORKERS", 4); err != nil {
		errs = append(errs, err)
	}
	if cfg.CPUWorkers, err = envInt("FOUNDRY_CPU_WORKERS", 2); err != nil {
		errs = append(errs, err)
	}
	if cfg.HumanApprovalWorkers, err = envInt("FOUNDRY_HUMAN_APPROVAL_WORKERS", 1); err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %v", errs)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// validate checks configuration values are within safe bounds.
func (c *Config) validate() error {
	if c.HTTPPort < 1 || c.HTTPPort > 65535 {
		return fmt.Errorf("FOUNDRY_HTTP_PORT must be between 1 and 65535, got %d", c.HTTPPort)
	}
	if c.GRPCPort < 1 || c.GRPCPort > 65535 {
		return fmt.Errorf("FOUNDRY_GRPC_PORT must be between 1 and 65535, got %d", c.GRPCPort)
	}
	checkWorkers := func(name string, val int) error {
		if val < 1 || val > 1000 {
			return fmt.Errorf("%s must be between 1 and 1000, got %d", name, val)
		}
		return nil
	}
	if err := checkWorkers("FOUNDRY_INFERENCE_WORKERS", c.InferenceWorkers); err != nil {
		return err
	}
	if err := checkWorkers("FOUNDRY_IO_WORKERS", c.IOWorkers); err != nil {
		return err
	}
	if err := checkWorkers("FOUNDRY_CPU_WORKERS", c.CPUWorkers); err != nil {
		return err
	}
	if err := checkWorkers("FOUNDRY_HUMAN_APPROVAL_WORKERS", c.HumanApprovalWorkers); err != nil {
		return err
	}
	if c.ShutdownTimeout < time.Second || c.ShutdownTimeout > 5*time.Minute {
		return fmt.Errorf("FOUNDRY_SHUTDOWN_TIMEOUT must be between 1s and 5m, got %s", c.ShutdownTimeout)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("FOUNDRY_LOG_LEVEL must be one of debug, info, warn, error; got %q", c.LogLevel)
	}
	return nil
}

// envStr returns the value of the environment variable key, or def if unset/empty.
func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envInt returns the integer value of the environment variable key, or def if unset/empty.
// Returns an error if the value is set but cannot be parsed as an integer.
func envInt(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("env %s=%q: not a valid integer", key, v)
	}
	return n, nil
}

// envBool returns the boolean value of the environment variable key, or def if unset/empty.
// Returns an error if the value is set but cannot be parsed as a boolean.
func envBool(key string, def bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("env %s=%q: not a valid boolean", key, v)
	}
	return b, nil
}

// envDuration returns the duration value of the environment variable key, or def if unset/empty.
// Returns an error if the value is set but cannot be parsed as a duration.
func envDuration(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("env %s=%q: not a valid duration", key, v)
	}
	return d, nil
}

// KnownEnvVars returns the list of environment variable names recognized by Foundry.
func KnownEnvVars() []string {
	return []string{
		"FOUNDRY_HTTP_PORT",
		"FOUNDRY_GRPC_PORT",
		"FOUNDRY_DEV_MODE",
		"FOUNDRY_DATABASE_URL",
		"FOUNDRY_OTLP_ENDPOINT",
		"FOUNDRY_SHUTDOWN_TIMEOUT",
		"FOUNDRY_INFERENCE_WORKERS",
		"FOUNDRY_IO_WORKERS",
		"FOUNDRY_CPU_WORKERS",
		"FOUNDRY_HUMAN_APPROVAL_WORKERS",
		"FOUNDRY_LOG_LEVEL",
		"FOUNDRY_API_KEY",
		"FOUNDRY_CORS_ORIGINS",
	}
}

// WarnUnknownEnvVars logs a warning for any FOUNDRY_* environment variables that
// are not in the known set (excluding FOUNDRY_SECRET_* which are user-defined).
func WarnUnknownEnvVars(logger *slog.Logger) {
	known := make(map[string]bool, len(KnownEnvVars()))
	for _, k := range KnownEnvVars() {
		known[k] = true
	}
	for _, env := range os.Environ() {
		key := env
		if idx := indexOf(env, '='); idx >= 0 {
			key = env[:idx]
		}
		if len(key) > 8 && key[:8] == "FOUNDRY_" {
			// FOUNDRY_SECRET_* vars are user-defined secrets, not config typos
			if len(key) > 15 && key[:15] == "FOUNDRY_SECRET_" {
				continue
			}
			if !known[key] {
				logger.Warn("unknown FOUNDRY_* environment variable (possible typo?)", slog.String("key", key))
			}
		}
	}
}

func indexOf(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
