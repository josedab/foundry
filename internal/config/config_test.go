package config

import (
	"os"
	"testing"
	"time"
)

func TestEnvStr(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		envValue string
		def      string
		want     string
	}{
		{"returns default when unset", "TEST_STR_UNSET", "", "default", "default"},
		{"returns env value when set", "TEST_STR_SET", "custom", "default", "custom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got := envStr(tt.key, tt.def)
			if got != tt.want {
				t.Errorf("envStr(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

func TestEnvInt(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		envValue string
		def      int
		want     int
	}{
		{"returns default when unset", "TEST_INT_UNSET", "", 42, 42},
		{"returns parsed value", "TEST_INT_SET", "100", 42, 100},
		{"returns default on invalid", "TEST_INT_INVALID", "abc", 42, 42},
		{"returns zero when set to zero", "TEST_INT_ZERO", "0", 42, 0},
		{"returns negative value", "TEST_INT_NEG", "-5", 42, -5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got := envInt(tt.key, tt.def)
			if got != tt.want {
				t.Errorf("envInt(%q) = %d, want %d", tt.key, got, tt.want)
			}
		})
	}
}

func TestEnvBool(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		envValue string
		def      bool
		want     bool
	}{
		{"returns default when unset", "TEST_BOOL_UNSET", "", true, true},
		{"returns true for 'true'", "TEST_BOOL_TRUE", "true", false, true},
		{"returns false for 'false'", "TEST_BOOL_FALSE", "false", true, false},
		{"returns true for '1'", "TEST_BOOL_ONE", "1", false, true},
		{"returns default on invalid", "TEST_BOOL_INVALID", "maybe", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got := envBool(tt.key, tt.def)
			if got != tt.want {
				t.Errorf("envBool(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestEnvDuration(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		envValue string
		def      time.Duration
		want     time.Duration
	}{
		{"returns default when unset", "TEST_DUR_UNSET", "", 30 * time.Second, 30 * time.Second},
		{"returns parsed duration", "TEST_DUR_SET", "5m", 30 * time.Second, 5 * time.Minute},
		{"returns default on invalid", "TEST_DUR_INVALID", "notaduration", 30 * time.Second, 30 * time.Second},
		{"parses milliseconds", "TEST_DUR_MS", "500ms", 1 * time.Second, 500 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got := envDuration(tt.key, tt.def)
			if got != tt.want {
				t.Errorf("envDuration(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestValidate_ClampsInvalidPorts(t *testing.T) {
	cfg := &Config{
		HTTPPort:             0,
		GRPCPort:             99999,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           2,
		HumanApprovalWorkers: 1,
		ShutdownTimeout:      30 * time.Second,
	}
	cfg.validate()
	if cfg.HTTPPort != 8080 {
		t.Errorf("expected HTTPPort 8080, got %d", cfg.HTTPPort)
	}
	if cfg.GRPCPort != 9090 {
		t.Errorf("expected GRPCPort 9090, got %d", cfg.GRPCPort)
	}
}

func TestValidate_ClampsInvalidWorkers(t *testing.T) {
	cfg := &Config{
		HTTPPort:             8080,
		GRPCPort:             9090,
		InferenceWorkers:     0,
		IOWorkers:            1001,
		CPUWorkers:           -1,
		HumanApprovalWorkers: 5000,
		ShutdownTimeout:      30 * time.Second,
	}
	cfg.validate()
	if cfg.InferenceWorkers != 2 {
		t.Errorf("expected InferenceWorkers 2, got %d", cfg.InferenceWorkers)
	}
	if cfg.IOWorkers != 4 {
		t.Errorf("expected IOWorkers 4, got %d", cfg.IOWorkers)
	}
	if cfg.CPUWorkers != 2 {
		t.Errorf("expected CPUWorkers 2, got %d", cfg.CPUWorkers)
	}
	if cfg.HumanApprovalWorkers != 1 {
		t.Errorf("expected HumanApprovalWorkers 1, got %d", cfg.HumanApprovalWorkers)
	}
}

func TestValidate_ClampsInvalidShutdownTimeout(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		want    time.Duration
	}{
		{"too low", 500 * time.Millisecond, 30 * time.Second},
		{"too high", 10 * time.Minute, 30 * time.Second},
		{"valid", 45 * time.Second, 45 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{
				HTTPPort:             8080,
				GRPCPort:             9090,
				InferenceWorkers:     2,
				IOWorkers:            4,
				CPUWorkers:           2,
				HumanApprovalWorkers: 1,
				ShutdownTimeout:      tt.timeout,
			}
			cfg.validate()
			if cfg.ShutdownTimeout != tt.want {
				t.Errorf("expected ShutdownTimeout %v, got %v", tt.want, cfg.ShutdownTimeout)
			}
		})
	}
}

func TestLoad_Defaults(t *testing.T) {
	// Clear any env vars that might affect the test
	envVars := []string{
		"FOUNDRY_HTTP_PORT", "FOUNDRY_GRPC_PORT", "FOUNDRY_DEV_MODE",
		"FOUNDRY_DATABASE_URL", "FOUNDRY_OTLP_ENDPOINT", "FOUNDRY_SHUTDOWN_TIMEOUT",
		"FOUNDRY_INFERENCE_WORKERS", "FOUNDRY_IO_WORKERS", "FOUNDRY_CPU_WORKERS",
		"FOUNDRY_HUMAN_APPROVAL_WORKERS", "FOUNDRY_LOG_LEVEL",
	}
	for _, key := range envVars {
		old := os.Getenv(key)
		os.Unsetenv(key)
		t.Cleanup(func() {
			if old != "" {
				os.Setenv(key, old)
			}
		})
	}

	cfg := Load()
	if cfg.HTTPPort != 8080 {
		t.Errorf("expected HTTPPort 8080, got %d", cfg.HTTPPort)
	}
	if cfg.DevMode != false {
		t.Error("expected DevMode false")
	}
	if cfg.DatabaseURL != "foundry.db" {
		t.Errorf("expected DatabaseURL 'foundry.db', got %q", cfg.DatabaseURL)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("expected LogLevel 'info', got %q", cfg.LogLevel)
	}
}
