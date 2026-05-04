package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewRuntimeShim(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	if shim.ID() == "" {
		t.Fatal("expected non-empty shim ID")
	}
}

func TestRegisterActivity(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.RegisterActivity(&ActivityInterceptor{
		Name:    "my-activity",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) { return nil, nil },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	names := shim.ActivityNames()
	if len(names) != 1 || names[0] != "my-activity" {
		t.Errorf("expected [my-activity], got %v", names)
	}
}

func TestRegisterActivity_Duplicate(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	handler := func(ctx context.Context, input map[string]interface{}) (interface{}, error) { return nil, nil }
	_ = shim.RegisterActivity(&ActivityInterceptor{Name: "a", Handler: handler})
	err := shim.RegisterActivity(&ActivityInterceptor{Name: "a", Handler: handler})
	if err == nil {
		t.Fatal("expected error for duplicate registration")
	}
	if !strings.Contains(err.Error(), "already registered") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestRegisterActivity_NilInterceptor(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	if err := shim.RegisterActivity(nil); err == nil {
		t.Fatal("expected error for nil interceptor")
	}
}

func TestRegisterActivity_EmptyName(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.RegisterActivity(&ActivityInterceptor{
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) { return nil, nil },
	})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestRegisterActivity_NilHandler(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.RegisterActivity(&ActivityInterceptor{Name: "x"})
	if err == nil {
		t.Fatal("expected error for nil handler")
	}
}

func TestExecuteActivity_Success(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterActivity(&ActivityInterceptor{
		Name: "greet",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) {
			return "hello " + input["name"].(string), nil
		},
	})

	result, err := shim.ExecuteActivity(context.Background(), "greet", map[string]interface{}{"name": "world"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "hello world" {
		t.Errorf("expected 'hello world', got %v", result)
	}
}

func TestExecuteActivity_NotRegistered(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_, err := shim.ExecuteActivity(context.Background(), "missing", nil)
	if err == nil {
		t.Fatal("expected error for unregistered activity")
	}
	if !strings.Contains(err.Error(), "not registered") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestExecuteActivity_WithTimeout(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{DefaultTimeout: 50 * time.Millisecond})
	_ = shim.RegisterActivity(&ActivityInterceptor{
		Name: "slow",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return "done", nil
			}
		},
	})

	_, err := shim.ExecuteActivity(context.Background(), "slow", nil)
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestExecuteActivity_WithRetry(t *testing.T) {
	attempts := 0
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterActivity(&ActivityInterceptor{
		Name: "flaky",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) {
			attempts++
			if attempts < 3 {
				return nil, errors.New("transient")
			}
			return "ok", nil
		},
		RetryPolicy: &InterceptorRetryPolicy{
			MaxAttempts:     3,
			InitialInterval: time.Millisecond,
			BackoffFactor:   1.0,
		},
	})

	result, err := shim.ExecuteActivity(context.Background(), "flaky", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "ok" {
		t.Errorf("expected 'ok', got %v", result)
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
}

func TestExecuteActivity_RetryExhausted(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterActivity(&ActivityInterceptor{
		Name: "always-fail",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) {
			return nil, errors.New("permanent")
		},
		RetryPolicy: &InterceptorRetryPolicy{
			MaxAttempts:     2,
			InitialInterval: time.Millisecond,
			BackoffFactor:   1.0,
		},
	})

	_, err := shim.ExecuteActivity(context.Background(), "always-fail", nil)
	if err == nil {
		t.Fatal("expected error after retries exhausted")
	}
	if !strings.Contains(err.Error(), "max attempts") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRegisterSignal(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.RegisterSignal(&SignalHandler{
		Name:    "pause",
		Handler: func(ctx context.Context, payload interface{}) error { return nil },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterSignal_Errors(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})

	if err := shim.RegisterSignal(nil); err == nil {
		t.Error("expected error for nil")
	}
	if err := shim.RegisterSignal(&SignalHandler{Handler: func(ctx context.Context, p interface{}) error { return nil }}); err == nil {
		t.Error("expected error for empty name")
	}
	if err := shim.RegisterSignal(&SignalHandler{Name: "x"}); err == nil {
		t.Error("expected error for nil handler")
	}

	handler := &SignalHandler{Name: "s", Handler: func(ctx context.Context, p interface{}) error { return nil }}
	_ = shim.RegisterSignal(handler)
	if err := shim.RegisterSignal(handler); err == nil {
		t.Error("expected error for duplicate")
	}
}

func TestHandleSignal(t *testing.T) {
	received := ""
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterSignal(&SignalHandler{
		Name: "update",
		Handler: func(ctx context.Context, payload interface{}) error {
			received = payload.(string)
			return nil
		},
	})

	err := shim.HandleSignal(context.Background(), "update", "data")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if received != "data" {
		t.Errorf("expected 'data', got %q", received)
	}
}

func TestHandleSignal_NotRegistered(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.HandleSignal(context.Background(), "missing", nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRegisterQuery(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	err := shim.RegisterQuery(&QueryHandler{
		Name:    "status",
		Handler: func(payload interface{}) (interface{}, error) { return "running", nil },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegisterQuery_Errors(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})

	if err := shim.RegisterQuery(nil); err == nil {
		t.Error("expected error for nil")
	}
	if err := shim.RegisterQuery(&QueryHandler{Handler: func(p interface{}) (interface{}, error) { return nil, nil }}); err == nil {
		t.Error("expected error for empty name")
	}
	if err := shim.RegisterQuery(&QueryHandler{Name: "x"}); err == nil {
		t.Error("expected error for nil handler")
	}

	handler := &QueryHandler{Name: "q", Handler: func(p interface{}) (interface{}, error) { return nil, nil }}
	_ = shim.RegisterQuery(handler)
	if err := shim.RegisterQuery(handler); err == nil {
		t.Error("expected error for duplicate")
	}
}

func TestHandleQuery(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterQuery(&QueryHandler{
		Name:    "count",
		Handler: func(payload interface{}) (interface{}, error) { return 42, nil },
	})

	result, err := shim.HandleQuery("count", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != 42 {
		t.Errorf("expected 42, got %v", result)
	}
}

func TestHandleQuery_NotRegistered(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_, err := shim.HandleQuery("missing", nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCompatibilityReport(t *testing.T) {
	shim := NewRuntimeShim(ShimConfig{})
	_ = shim.RegisterActivity(&ActivityInterceptor{
		Name:    "a1",
		Handler: func(ctx context.Context, input map[string]interface{}) (interface{}, error) { return nil, nil },
	})
	_ = shim.RegisterSignal(&SignalHandler{
		Name:    "s1",
		Handler: func(ctx context.Context, p interface{}) error { return nil },
	})
	_ = shim.RegisterQuery(&QueryHandler{
		Name:    "q1",
		Handler: func(p interface{}) (interface{}, error) { return nil, nil },
	})

	// Execute an activity to bump stats
	_, _ = shim.ExecuteActivity(context.Background(), "a1", nil)

	report := shim.CompatibilityReport()
	if report.ShimID != shim.ID() {
		t.Errorf("expected shim ID %q, got %q", shim.ID(), report.ShimID)
	}
	if report.RegisteredActivities != 1 {
		t.Errorf("expected 1 registered activity, got %d", report.RegisteredActivities)
	}
	if report.RegisteredSignals != 1 {
		t.Errorf("expected 1 registered signal, got %d", report.RegisteredSignals)
	}
	if report.RegisteredQueries != 1 {
		t.Errorf("expected 1 registered query, got %d", report.RegisteredQueries)
	}
	if report.ActivitiesExecuted != 1 {
		t.Errorf("expected 1 executed activity, got %d", report.ActivitiesExecuted)
	}
	if len(report.SupportedPatterns) == 0 {
		t.Error("expected supported patterns")
	}
	if len(report.UnsupportedPatterns) == 0 {
		t.Error("expected unsupported patterns")
	}
}

func TestShimConfig_Defaults(t *testing.T) {
	var cfg ShimConfig
	if cfg.logger() == nil {
		t.Error("expected default logger")
	}
	if cfg.signalBufferSize() != 16 {
		t.Errorf("expected default buffer size 16, got %d", cfg.signalBufferSize())
	}
}

func TestShimConfig_Custom(t *testing.T) {
	cfg := ShimConfig{SignalBufferSize: 32}
	if cfg.signalBufferSize() != 32 {
		t.Errorf("expected 32, got %d", cfg.signalBufferSize())
	}
}
