package cloud

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestRecordEvent(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanStarter)

	event, err := me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 5, "test")
	if err != nil {
		t.Fatal(err)
	}
	if event.TenantID != "t1" {
		t.Errorf("expected t1, got %s", event.TenantID)
	}
	if event.Type != UsageTypeAPICalls {
		t.Errorf("expected api_calls, got %s", event.Type)
	}
	if event.Quantity != 5 {
		t.Errorf("expected 5, got %d", event.Quantity)
	}
	if event.ID == "" {
		t.Error("expected non-empty ID")
	}
}

func TestRecordEventInvalidQuantity(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()

	_, err := me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 0, "")
	if err == nil {
		t.Error("expected error for zero quantity")
	}
	_, err = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, -1, "")
	if err == nil {
		t.Error("expected error for negative quantity")
	}
}

func TestGetCurrentUsage(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanStarter)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 10, "")
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeLLMTokens, 500, "")

	meter, err := me.GetCurrentUsage(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if meter.Counters[UsageTypeAPICalls] != 10 {
		t.Errorf("expected 10 api_calls, got %d", meter.Counters[UsageTypeAPICalls])
	}
	if meter.Counters[UsageTypeLLMTokens] != 500 {
		t.Errorf("expected 500 llm_tokens, got %d", meter.Counters[UsageTypeLLMTokens])
	}
}

func TestGetCurrentUsageNotFound(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	_, err := me.GetCurrentUsage(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for unknown tenant")
	}
}

func TestCheckRateLimit(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanFree)

	// Under limit
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 50, "")
	err := me.CheckRateLimit(ctx, "t1", UsageTypeAPICalls)
	if err != nil {
		t.Fatalf("unexpected rate limit error: %v", err)
	}

	// At limit (free plan: 100 API calls/day)
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 50, "")
	err = me.CheckRateLimit(ctx, "t1", UsageTypeAPICalls)
	if err == nil {
		t.Error("expected rate limit error")
	}
}

func TestCheckRateLimitUnregistered(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	err := me.CheckRateLimit(ctx, "unknown", UsageTypeAPICalls)
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestCheckRateLimitUnlimited(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanEnterprise)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 999999, "")
	err := me.CheckRateLimit(ctx, "t1", UsageTypeAPICalls)
	if err != nil {
		t.Errorf("enterprise should have unlimited API calls: %v", err)
	}
}

func TestDetectOverages(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanFree)

	// Push to 90% of limit (free: 100 API calls/day)
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 90, "")

	alerts, err := me.DetectOverages(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(alerts))
	}
	if alerts[0].Type != UsageTypeAPICalls {
		t.Errorf("expected api_calls alert, got %s", alerts[0].Type)
	}
	if alerts[0].Percent != 90 {
		t.Errorf("expected 90%%, got %.0f%%", alerts[0].Percent)
	}
}

func TestDetectOveragesNoAlert(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanFree)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 10, "")
	alerts, err := me.DetectOverages(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 0 {
		t.Errorf("expected no alerts, got %d", len(alerts))
	}
}

func TestDetectOveragesUnregistered(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	_, err := me.DetectOverages(ctx, "unknown")
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestGetAlerts(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanFree)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 90, "")
	_, _ = me.DetectOverages(ctx, "t1")

	alerts := me.GetAlerts(ctx, "t1")
	if len(alerts) != 1 {
		t.Errorf("expected 1 alert, got %d", len(alerts))
	}

	// No alerts for untracked tenant
	alerts = me.GetAlerts(ctx, "unknown")
	if len(alerts) != 0 {
		t.Errorf("expected 0 alerts for unknown tenant, got %d", len(alerts))
	}
}

func TestAggregateBillingPeriod(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanStarter)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 1500, "")
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeComputeTime, 100, "")
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeLLMTokens, 200, "")

	from := time.Now().UTC().Add(-1 * time.Hour)
	to := time.Now().UTC().Add(1 * time.Hour)

	summary, err := me.AggregateBillingPeriod(ctx, "t1", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Usage[UsageTypeAPICalls] != 1500 {
		t.Errorf("expected 1500 api_calls, got %d", summary.Usage[UsageTypeAPICalls])
	}
	// Starter plan: 1000 included, 500 overage at $0.01 each = $5
	if summary.OverageCharges != 5.0 {
		t.Errorf("expected $5.00 overage, got $%.2f", summary.OverageCharges)
	}
}

func TestAggregateBillingPeriodUnregistered(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	from := time.Now().UTC().Add(-1 * time.Hour)
	to := time.Now().UTC().Add(1 * time.Hour)
	_, err := me.AggregateBillingPeriod(ctx, "unknown", from, to)
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestResetMeter(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanStarter)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 50, "")
	me.ResetMeter(ctx, "t1")

	meter, err := me.GetCurrentUsage(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if meter.Counters[UsageTypeAPICalls] != 0 {
		t.Errorf("expected 0 after reset, got %d", meter.Counters[UsageTypeAPICalls])
	}
}

func TestMeteringMultipleTypes(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanPro)

	_, _ = me.RecordEvent(ctx, "t1", UsageTypeAPICalls, 100, "")
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeComputeTime, 3600, "")
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeLLMTokens, 50000, "")

	meter, err := me.GetCurrentUsage(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if meter.Counters[UsageTypeAPICalls] != 100 {
		t.Errorf("expected 100, got %d", meter.Counters[UsageTypeAPICalls])
	}
	if meter.Counters[UsageTypeComputeTime] != 3600 {
		t.Errorf("expected 3600, got %d", meter.Counters[UsageTypeComputeTime])
	}
	if meter.Counters[UsageTypeLLMTokens] != 50000 {
		t.Errorf("expected 50000, got %d", meter.Counters[UsageTypeLLMTokens])
	}
}

func TestLLMTokenRateLimit(t *testing.T) {
	me := NewMeteringEngine(slog.Default())
	ctx := context.Background()
	me.RegisterTenant(ctx, "t1", PlanFree)

	// Free plan: 10000 LLM tokens/day
	_, _ = me.RecordEvent(ctx, "t1", UsageTypeLLMTokens, 10000, "")
	err := me.CheckRateLimit(ctx, "t1", UsageTypeLLMTokens)
	if err == nil {
		t.Error("expected rate limit error for LLM tokens")
	}
}
