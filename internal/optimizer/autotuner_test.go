package optimizer

import (
	"log/slog"
	"testing"
)

func TestAutoTuner_DryRun(t *testing.T) {
	store := newMockStore()
	engine := NewEngine(store, slog.Default())
	ao := NewAdaptiveOptimizer(
		RoutingPolicy{Strategy: StrategyBalanced, QualityFloor: 0.7},
		QualityGuardrail{MinQuality: 0.7, WindowSize: 100, FailureThreshold: 10},
		RouterConfig{QualityThreshold: 0.7, MaxCostUSD: 1.0},
		slog.Default(),
	)
	tuner := NewAutoTuner(engine, ao)
	if tuner == nil {
		t.Fatal("expected non-nil auto tuner")
	}
}

func TestFeedbackLoop_RecordAndReport(t *testing.T) {
	loop := NewFeedbackLoop()

	loop.RecordOutcome("opt-1", 0.50, true)
	loop.RecordOutcome("opt-2", 0.20, true)
	loop.RecordOutcome("opt-3", 0.00, false)

	report := loop.GetEffectiveness()
	if report.TotalApplied != 3 {
		t.Fatalf("expected 3 applied, got %d", report.TotalApplied)
	}
	if report.ActualSavings != 0.70 {
		t.Fatalf("expected 0.70 total saving, got %f", report.ActualSavings)
	}
}

func TestFeedbackLoop_EmptyReport(t *testing.T) {
	loop := NewFeedbackLoop()
	report := loop.GetEffectiveness()
	if report.TotalApplied != 0 {
		t.Fatal("expected 0 for empty loop")
	}
	if report.SuccessRate != 0 {
		t.Fatal("expected 0 success rate for empty loop")
	}
}
