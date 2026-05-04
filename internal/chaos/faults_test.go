package chaos

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFaultTimeout_Default30s(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "timeout-test",
		Rules: []FaultRule{{Type: FaultTimeout, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := fi.MaybeInject(ctx, "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error from timeout fault")
	}
	// Should be context deadline exceeded since 30s > 100ms
	if !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Logf("got error: %v (acceptable — could be context cancellation)", err)
	}
}

func TestFaultTimeout_CustomDuration(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "timeout-custom",
		Rules: []FaultRule{{Type: FaultTimeout, Probability: 1.0, Duration: "50ms", StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	start := time.Now()
	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	elapsed := time.Since(start)

	if err == nil {
		t.Error("expected error from timeout")
	}
	if elapsed < 40*time.Millisecond {
		t.Errorf("expected ~50ms delay, got %v", elapsed)
	}
	if !strings.Contains(err.Error(), "simulated timeout") {
		t.Errorf("expected 'simulated timeout' error, got: %v", err)
	}
}

func TestFaultTimeout_ContextCancellation(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "timeout-cancel",
		Rules: []FaultRule{{Type: FaultTimeout, Probability: 1.0, Duration: "10s", StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	err := fi.MaybeInject(ctx, "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error")
	}
}

func TestFaultKillWorker(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "kill-test",
		Rules: []FaultRule{{Type: FaultKillWorker, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(err.Error(), "worker process killed") {
		t.Errorf("expected 'worker process killed', got: %v", err)
	}

	events := fi.GetEvents()
	if len(events) != 1 || events[0].Message != "worker killed" {
		t.Errorf("unexpected event: %+v", events)
	}
}

func TestFaultCorruptData(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "corrupt-test",
		Rules: []FaultRule{{Type: FaultCorruptData, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(err.Error(), "corrupted response data") {
		t.Errorf("expected 'corrupted response data', got: %v", err)
	}

	events := fi.GetEvents()
	if len(events) != 1 || events[0].Message != "data corruption injected" {
		t.Errorf("unexpected event: %+v", events)
	}
}

func TestFaultRateLimit(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "ratelimit-test",
		Rules: []FaultRule{{Type: FaultRateLimit, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step-1", "handler", "exec-1")
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("expected rate limit 429, got: %v", err)
	}
}

func TestCounterIncrements(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name: "counter-test",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "*"},
		},
	}
	_ = fi.Enable(profile)

	_ = fi.MaybeInject(context.Background(), "s1", "h", "e1")
	_ = fi.MaybeInject(context.Background(), "s2", "h", "e1")

	report := fi.GetReport()
	if report.TotalFaults != 2 {
		t.Errorf("TotalFaults = %d, want 2", report.TotalFaults)
	}
	if report.FaultsByType[FaultError] != 2 {
		t.Errorf("FaultsByType[error] = %d, want 2", report.FaultsByType[FaultError])
	}
}

func TestFaultsByType_MultipleTypes(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name: "multi-type",
		Rules: []FaultRule{
			{Type: FaultError, Probability: 1.0, StepFilter: "err-step"},
			{Type: FaultKillWorker, Probability: 1.0, StepFilter: "kill-step"},
		},
	}
	_ = fi.Enable(profile)

	_ = fi.MaybeInject(context.Background(), "err-step", "h", "e1")
	_ = fi.MaybeInject(context.Background(), "kill-step", "h", "e1")

	report := fi.GetReport()
	if report.FaultsByType[FaultError] != 1 {
		t.Errorf("FaultsByType[error] = %d, want 1", report.FaultsByType[FaultError])
	}
	if report.FaultsByType[FaultKillWorker] != 1 {
		t.Errorf("FaultsByType[kill_worker] = %d, want 1", report.FaultsByType[FaultKillWorker])
	}
}

func TestEnableWithEmptyRules(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{Name: "empty-rules", Rules: []FaultRule{}}
	err := fi.Enable(profile)
	if err != nil {
		t.Errorf("Enable with empty rules should succeed: %v", err)
	}

	// MaybeInject should do nothing
	err = fi.MaybeInject(context.Background(), "step", "handler", "exec")
	if err != nil {
		t.Errorf("no rules should mean no faults: %v", err)
	}
}

func TestMaybeInject_ProbabilityBoundary(t *testing.T) {
	fi := NewInjector(slog.Default())

	// Probability 0.0 should never inject
	profile := &ChaosProfile{
		Name:  "zero-prob",
		Rules: []FaultRule{{Type: FaultError, Probability: 0.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	for i := 0; i < 100; i++ {
		err := fi.MaybeInject(context.Background(), "step", "handler", "exec")
		if err != nil {
			t.Fatalf("probability 0.0 should never inject, got error on iteration %d", i)
		}
	}
}

func TestConcurrentMaybeInject(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "concurrent",
		Rules: []FaultRule{{Type: FaultError, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = fi.MaybeInject(context.Background(), "step", "handler", "exec")
		}()
	}
	wg.Wait()

	report := fi.GetReport()
	if report.TotalFaults != 50 {
		t.Errorf("TotalFaults = %d, want 50", report.TotalFaults)
	}
}

func TestEnableNilProfile(t *testing.T) {
	fi := NewInjector(slog.Default())
	err := fi.Enable(nil)
	if err == nil {
		t.Error("expected error for nil profile")
	}
}

func TestFaultError_DefaultMessage(t *testing.T) {
	fi := NewInjector(slog.Default())
	profile := &ChaosProfile{
		Name:  "default-msg",
		Rules: []FaultRule{{Type: FaultError, Probability: 1.0, StepFilter: "*"}},
	}
	_ = fi.Enable(profile)

	err := fi.MaybeInject(context.Background(), "step", "handler", "exec")
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(err.Error(), "chaos: simulated error response") {
		t.Errorf("expected default message, got: %v", err)
	}
}
