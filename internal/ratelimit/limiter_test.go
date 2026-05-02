package ratelimit

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestBasicRateLimiting(t *testing.T) {
	l := NewLimiter(slog.Default())
	l.Configure("openai", ProviderConfig{
		RequestsPerMinute: 10,
		BurstSize:         3,
	})

	ctx := context.Background()

	// First 3 should succeed (burst)
	for i := 0; i < 3; i++ {
		if err := l.Allow(ctx, "openai"); err != nil {
			t.Fatalf("request %d should be allowed: %v", i, err)
		}
	}

	// 4th should fail (burst exhausted, not enough refill)
	if err := l.Allow(ctx, "openai"); err == nil {
		t.Fatal("request should be rate limited")
	}
}

func TestUnconfiguredProvider(t *testing.T) {
	l := NewLimiter(slog.Default())
	if err := l.Allow(context.Background(), "unknown"); err != nil {
		t.Fatalf("unconfigured provider should be allowed: %v", err)
	}
}

func TestCircuitBreaker(t *testing.T) {
	l := NewLimiter(slog.Default())
	l.Configure("anthropic", ProviderConfig{
		RequestsPerMinute: 1000,
		BurstSize:         100,
		FailureThreshold:  3,
		ResetTimeout:      100 * time.Millisecond,
	})

	ctx := context.Background()

	// Record 3 failures → circuit opens
	for i := 0; i < 3; i++ {
		_ = l.Allow(ctx, "anthropic")
		l.RecordFailure("anthropic")
	}

	// Should be blocked
	if err := l.Allow(ctx, "anthropic"); err == nil {
		t.Fatal("circuit should be open")
	}

	status, _ := l.Status("anthropic")
	if status.CircuitState != CircuitOpen {
		t.Fatalf("expected open, got %s", status.CircuitState)
	}

	// Wait for reset timeout
	time.Sleep(150 * time.Millisecond)

	// Should be half-open
	if err := l.Allow(ctx, "anthropic"); err != nil {
		t.Fatalf("half-open should allow probe: %v", err)
	}

	// Success closes circuit
	l.RecordSuccess("anthropic")
	status, _ = l.Status("anthropic")
	if status.CircuitState != CircuitClosed {
		t.Fatalf("expected closed, got %s", status.CircuitState)
	}
}

func TestCircuitBreakerHalfOpenFailure(t *testing.T) {
	l := NewLimiter(slog.Default())
	l.Configure("google", ProviderConfig{
		RequestsPerMinute: 1000,
		BurstSize:         100,
		FailureThreshold:  2,
		ResetTimeout:      50 * time.Millisecond,
	})

	ctx := context.Background()
	_ = l.Allow(ctx, "google")
	l.RecordFailure("google")
	_ = l.Allow(ctx, "google")
	l.RecordFailure("google")

	time.Sleep(60 * time.Millisecond)
	_ = l.Allow(ctx, "google") // probe
	l.RecordFailure("google")  // probe fails

	status, _ := l.Status("google")
	if status.CircuitState != CircuitOpen {
		t.Fatalf("expected re-opened, got %s", status.CircuitState)
	}
}

func TestReset(t *testing.T) {
	l := NewLimiter(slog.Default())
	l.Configure("test", ProviderConfig{
		RequestsPerMinute: 10,
		BurstSize:         2,
		FailureThreshold:  1,
	})

	ctx := context.Background()
	_ = l.Allow(ctx, "test")
	_ = l.Allow(ctx, "test")
	l.RecordFailure("test")

	if err := l.Reset("test"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	status, _ := l.Status("test")
	if status.CircuitState != CircuitClosed {
		t.Fatal("expected closed after reset")
	}
	if status.ConsecutiveFails != 0 {
		t.Fatal("expected 0 failures after reset")
	}
}

func TestAllStatuses(t *testing.T) {
	l := NewLimiter(slog.Default())
	l.Configure("a", ProviderConfig{RequestsPerMinute: 100, BurstSize: 10})
	l.Configure("b", ProviderConfig{RequestsPerMinute: 200, BurstSize: 20})

	statuses := l.AllStatuses()
	if len(statuses) != 2 {
		t.Fatalf("expected 2, got %d", len(statuses))
	}
}
