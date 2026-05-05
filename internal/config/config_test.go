package config

import (
	"bytes"
	"log/slog"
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
		wantErr  bool
	}{
		{"returns default when unset", "TEST_INT_UNSET", "", 42, 42, false},
		{"returns parsed value", "TEST_INT_SET", "100", 42, 100, false},
		{"returns error on invalid", "TEST_INT_INVALID", "abc", 42, 0, true},
		{"returns zero when set to zero", "TEST_INT_ZERO", "0", 42, 0, false},
		{"returns negative value", "TEST_INT_NEG", "-5", 42, -5, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got, err := envInt(tt.key, tt.def)
			if (err != nil) != tt.wantErr {
				t.Errorf("envInt(%q) error = %v, wantErr %v", tt.key, err, tt.wantErr)
			}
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
		wantErr  bool
	}{
		{"returns default when unset", "TEST_BOOL_UNSET", "", true, true, false},
		{"returns true for 'true'", "TEST_BOOL_TRUE", "true", false, true, false},
		{"returns false for 'false'", "TEST_BOOL_FALSE", "false", true, false, false},
		{"returns true for '1'", "TEST_BOOL_ONE", "1", false, true, false},
		{"returns error on invalid", "TEST_BOOL_INVALID", "maybe", false, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got, err := envBool(tt.key, tt.def)
			if (err != nil) != tt.wantErr {
				t.Errorf("envBool(%q) error = %v, wantErr %v", tt.key, err, tt.wantErr)
			}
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
		wantErr  bool
	}{
		{"returns default when unset", "TEST_DUR_UNSET", "", 30 * time.Second, 30 * time.Second, false},
		{"returns parsed duration", "TEST_DUR_SET", "5m", 30 * time.Second, 5 * time.Minute, false},
		{"returns error on invalid", "TEST_DUR_INVALID", "notaduration", 30 * time.Second, 0, true},
		{"parses milliseconds", "TEST_DUR_MS", "500ms", 1 * time.Second, 500 * time.Millisecond, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				os.Setenv(tt.key, tt.envValue)
				t.Cleanup(func() { os.Unsetenv(tt.key) })
			}
			got, err := envDuration(tt.key, tt.def)
			if (err != nil) != tt.wantErr {
				t.Errorf("envDuration(%q) error = %v, wantErr %v", tt.key, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("envDuration(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestValidate_RejectsInvalidPorts(t *testing.T) {
	cfg := &Config{
		HTTPPort:             0,
		GRPCPort:             9090,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           2,
		HumanApprovalWorkers: 1,
		ShutdownTimeout:      30 * time.Second,
		LogLevel:             "info",
	}
	if err := cfg.validate(); err == nil {
		t.Error("expected error for HTTPPort 0")
	}

	cfg.HTTPPort = 8080
	cfg.GRPCPort = 99999
	if err := cfg.validate(); err == nil {
		t.Error("expected error for GRPCPort 99999")
	}
}

func TestValidate_RejectsInvalidWorkers(t *testing.T) {
	base := Config{
		HTTPPort:             8080,
		GRPCPort:             9090,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           2,
		HumanApprovalWorkers: 1,
		ShutdownTimeout:      30 * time.Second,
		LogLevel:             "info",
	}

	cfg := base
	cfg.InferenceWorkers = 0
	if err := cfg.validate(); err == nil {
		t.Error("expected error for InferenceWorkers 0")
	}

	cfg = base
	cfg.IOWorkers = 1001
	if err := cfg.validate(); err == nil {
		t.Error("expected error for IOWorkers 1001")
	}
}

func TestValidate_RejectsInvalidShutdownTimeout(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		wantErr bool
	}{
		{"too low", 500 * time.Millisecond, true},
		{"too high", 10 * time.Minute, true},
		{"valid", 45 * time.Second, false},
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
				LogLevel:             "info",
			}
			err := cfg.validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("validate() error = %v, wantErr %v", err, tt.wantErr)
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

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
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

func TestLoad_RejectsInvalidEnvVar(t *testing.T) {
	os.Setenv("FOUNDRY_HTTP_PORT", "banana")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_HTTP_PORT") })

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for FOUNDRY_HTTP_PORT=banana")
	}
}

func TestWarnUnknownEnvVars(t *testing.T) {
	os.Setenv("FOUNDRY_DEV_MOD", "true") // typo of FOUNDRY_DEV_MODE
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_DEV_MOD") })

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	WarnUnknownEnvVars(logger)

	if !bytes.Contains(buf.Bytes(), []byte("FOUNDRY_DEV_MOD")) {
		t.Errorf("expected warning about FOUNDRY_DEV_MOD, got: %s", buf.String())
	}
}

func TestWarnUnknownEnvVars_IgnoresSecrets(t *testing.T) {
	os.Setenv("FOUNDRY_SECRET_MY_KEY", "val")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_SECRET_MY_KEY") })

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	WarnUnknownEnvVars(logger)

	if bytes.Contains(buf.Bytes(), []byte("FOUNDRY_SECRET_MY_KEY")) {
		t.Error("should not warn about FOUNDRY_SECRET_* variables")
	}
}

func TestLoad_MultipleInvalidEnvVars(t *testing.T) {
	os.Setenv("FOUNDRY_HTTP_PORT", "banana")
	os.Setenv("FOUNDRY_GRPC_PORT", "cherry")
	os.Setenv("FOUNDRY_DEV_MODE", "maybe")
	t.Cleanup(func() {
		os.Unsetenv("FOUNDRY_HTTP_PORT")
		os.Unsetenv("FOUNDRY_GRPC_PORT")
		os.Unsetenv("FOUNDRY_DEV_MODE")
	})

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for multiple invalid env vars")
	}
}

func TestLoad_AllEnvVarsSet(t *testing.T) {
	envs := map[string]string{
		"FOUNDRY_HTTP_PORT":             "9000",
		"FOUNDRY_GRPC_PORT":             "9001",
		"FOUNDRY_DEV_MODE":              "true",
		"FOUNDRY_DATABASE_URL":          "postgres://localhost/foundry",
		"FOUNDRY_OTLP_ENDPOINT":         "http://otel:4317",
		"FOUNDRY_SHUTDOWN_TIMEOUT":      "45s",
		"FOUNDRY_INFERENCE_WORKERS":     "8",
		"FOUNDRY_IO_WORKERS":            "16",
		"FOUNDRY_CPU_WORKERS":           "4",
		"FOUNDRY_HUMAN_APPROVAL_WORKERS": "2",
		"FOUNDRY_LOG_LEVEL":             "debug",
	}
	for k, v := range envs {
		os.Setenv(k, v)
		t.Cleanup(func() { os.Unsetenv(k) })
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPPort != 9000 {
		t.Errorf("expected HTTPPort 9000, got %d", cfg.HTTPPort)
	}
	if cfg.GRPCPort != 9001 {
		t.Errorf("expected GRPCPort 9001, got %d", cfg.GRPCPort)
	}
	if !cfg.DevMode {
		t.Error("expected DevMode true")
	}
	if cfg.DatabaseURL != "postgres://localhost/foundry" {
		t.Errorf("unexpected DatabaseURL: %q", cfg.DatabaseURL)
	}
	if cfg.ShutdownTimeout != 45*time.Second {
		t.Errorf("expected ShutdownTimeout 45s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.InferenceWorkers != 8 {
		t.Errorf("expected InferenceWorkers 8, got %d", cfg.InferenceWorkers)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("expected LogLevel debug, got %s", cfg.LogLevel)
	}
}

func TestValidate_RejectsInvalidLogLevel(t *testing.T) {
	cfg := &Config{
		HTTPPort:             8080,
		GRPCPort:             9090,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           2,
		HumanApprovalWorkers: 1,
		ShutdownTimeout:      30 * time.Second,
		LogLevel:             "verbose",
	}
	if err := cfg.validate(); err == nil {
		t.Error("expected error for invalid log level 'verbose'")
	}
}

func TestValidate_AcceptsAllLogLevels(t *testing.T) {
	for _, level := range []string{"debug", "info", "warn", "error"} {
		cfg := &Config{
			HTTPPort:             8080,
			GRPCPort:             9090,
			InferenceWorkers:     2,
			IOWorkers:            4,
			CPUWorkers:           2,
			HumanApprovalWorkers: 1,
			ShutdownTimeout:      30 * time.Second,
			LogLevel:             level,
		}
		if err := cfg.validate(); err != nil {
			t.Errorf("expected no error for log level %q, got: %v", level, err)
		}
	}
}

func TestKnownEnvVars(t *testing.T) {
	known := KnownEnvVars()
	if len(known) == 0 {
		t.Fatal("expected non-empty known env vars")
	}
	// Verify key vars are present
	has := func(s string) bool {
		for _, k := range known {
			if k == s {
				return true
			}
		}
		return false
	}
	for _, k := range []string{"FOUNDRY_HTTP_PORT", "FOUNDRY_LOG_LEVEL", "FOUNDRY_DATABASE_URL"} {
		if !has(k) {
			t.Errorf("expected %s in known env vars", k)
		}
	}
}

func TestLoad_InvalidDuration(t *testing.T) {
	os.Setenv("FOUNDRY_SHUTDOWN_TIMEOUT", "notaduration")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_SHUTDOWN_TIMEOUT") })

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid duration")
	}
}

func TestLoad_RejectsOutOfRangePort(t *testing.T) {
	os.Setenv("FOUNDRY_HTTP_PORT", "99999")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_HTTP_PORT") })

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for out-of-range port")
	}
}

func TestLoad_RejectsInvalidWorkerCount(t *testing.T) {
	os.Setenv("FOUNDRY_INFERENCE_WORKERS", "0")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_INFERENCE_WORKERS") })

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for zero workers")
	}
}

func TestLoad_RejectsInvalidLogLevel(t *testing.T) {
	os.Setenv("FOUNDRY_LOG_LEVEL", "verbose")
	t.Cleanup(func() { os.Unsetenv("FOUNDRY_LOG_LEVEL") })

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid log level")
	}
}

func TestIndexOf_NotFound(t *testing.T) {
	result := indexOf("no-equals-sign", '=')
	if result != -1 {
		t.Errorf("expected -1, got %d", result)
	}
}

func TestValidate_RejectsHumanApprovalWorkersOutOfRange(t *testing.T) {
	cfg := &Config{
		HTTPPort:             8080,
		GRPCPort:             9090,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           2,
		HumanApprovalWorkers: 1001,
		ShutdownTimeout:      30 * time.Second,
		LogLevel:             "info",
	}
	if err := cfg.validate(); err == nil {
		t.Error("expected error for HumanApprovalWorkers 1001")
	}
}

func TestValidate_RejectsCPUWorkersOutOfRange(t *testing.T) {
	cfg := &Config{
		HTTPPort:             8080,
		GRPCPort:             9090,
		InferenceWorkers:     2,
		IOWorkers:            4,
		CPUWorkers:           0,
		HumanApprovalWorkers: 1,
		ShutdownTimeout:      30 * time.Second,
		LogLevel:             "info",
	}
	if err := cfg.validate(); err == nil {
		t.Error("expected error for CPUWorkers 0")
	}
}
