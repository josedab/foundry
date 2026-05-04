package optimizer

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func adaptiveTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// ---------------------------------------------------------------------------
// CostLearner tests
// ---------------------------------------------------------------------------

func TestCostLearner_Record(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())

	cl.Record(LearningRecord{
		StepID: "s1", ModelUsed: "gpt-4o",
		CostUSD: 0.10, QualityScore: 0.95, LatencyMs: 200,
	})
	cl.Record(LearningRecord{
		StepID: "s1", ModelUsed: "gpt-4o",
		CostUSD: 0.12, QualityScore: 0.90, LatencyMs: 220,
	})

	p := cl.Profile("s1", "gpt-4o")
	if p == nil {
		t.Fatal("expected profile for s1/gpt-4o")
	}
	if p.Observations != 2 {
		t.Errorf("expected 2 observations, got %d", p.Observations)
	}
	if p.AvgCost < 0.10 || p.AvgCost > 0.12 {
		t.Errorf("unexpected avg cost: %f", p.AvgCost)
	}
	if p.MinQuality != 0.90 {
		t.Errorf("expected min quality 0.90, got %f", p.MinQuality)
	}
	if p.MaxCost != 0.12 {
		t.Errorf("expected max cost 0.12, got %f", p.MaxCost)
	}
}

func TestCostLearner_ProfileNotFound(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	if p := cl.Profile("nope", "nope"); p != nil {
		t.Error("expected nil for unknown profile")
	}
}

func TestCostLearner_ProfilesForStep(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	cl.Record(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.90})
	cl.Record(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o-mini", CostUSD: 0.01, QualityScore: 0.85})

	profiles := cl.ProfilesForStep("s1")
	if len(profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(profiles))
	}
}

func TestCostLearner_ProfilesForStep_Empty(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	if profiles := cl.ProfilesForStep("unknown"); profiles != nil {
		t.Error("expected nil for unknown step")
	}
}

func TestCostLearner_Records(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	cl.Record(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.90})
	recs := cl.Records()
	if len(recs) != 1 {
		t.Fatalf("expected 1 record, got %d", len(recs))
	}
	if recs[0].RecordedAt.IsZero() {
		t.Error("expected non-zero RecordedAt")
	}
}

// ---------------------------------------------------------------------------
// AutoRouter tests
// ---------------------------------------------------------------------------

func seedLearner(cl *CostLearner) {
	// Expensive, high-quality model.
	for i := 0; i < 10; i++ {
		cl.Record(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.95, LatencyMs: 200})
	}
	// Cheap, decent quality model.
	for i := 0; i < 10; i++ {
		cl.Record(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o-mini", CostUSD: 0.003, QualityScore: 0.88, LatencyMs: 100})
	}
	// Low quality model (should be filtered out).
	for i := 0; i < 10; i++ {
		cl.Record(LearningRecord{StepID: "s1", ModelUsed: "cheap-bad", CostUSD: 0.001, QualityScore: 0.40, LatencyMs: 50})
	}
}

func TestAutoRouter_CostOptimized(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)

	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())
	d := router.Route("s1", "gpt-4o", StrategyCostOptimized)

	if d.SelectedModel != "gpt-4o-mini" {
		t.Errorf("expected gpt-4o-mini, got %s", d.SelectedModel)
	}
	if d.EstimatedSave <= 0 {
		t.Errorf("expected positive savings, got %f", d.EstimatedSave)
	}
}

func TestAutoRouter_QualityFirst(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)

	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())
	d := router.Route("s1", "gpt-4o-mini", StrategyQualityFirst)

	if d.SelectedModel != "gpt-4o" {
		t.Errorf("expected gpt-4o for quality first, got %s", d.SelectedModel)
	}
}

func TestAutoRouter_Balanced(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)

	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())
	d := router.Route("s1", "gpt-4o", StrategyBalanced)

	// gpt-4o-mini: 0.88/0.003 ≈ 293, gpt-4o: 0.95/0.10 ≈ 9.5 → mini wins
	if d.SelectedModel != "gpt-4o-mini" {
		t.Errorf("expected gpt-4o-mini for balanced, got %s", d.SelectedModel)
	}
}

func TestAutoRouter_BudgetAware(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)

	router := NewAutoRouter(RouterConfig{
		QualityThreshold: 0.80,
		MaxCostUSD:       0.05,
	}, cl, adaptiveTestLogger())
	d := router.Route("s1", "gpt-4o", StrategyBudgetAware)

	if d.SelectedModel != "gpt-4o-mini" {
		t.Errorf("expected gpt-4o-mini under budget, got %s", d.SelectedModel)
	}
}

func TestAutoRouter_BudgetAware_AllTooExpensive(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)

	router := NewAutoRouter(RouterConfig{
		QualityThreshold: 0.80,
		MaxCostUSD:       0.001, // nothing qualifies
	}, cl, adaptiveTestLogger())
	d := router.Route("s1", "gpt-4o", StrategyBudgetAware)

	if d.SelectedModel != "gpt-4o" {
		t.Errorf("expected fallback to original model, got %s", d.SelectedModel)
	}
}

func TestAutoRouter_NoData(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())
	d := router.Route("unknown-step", "gpt-4o", StrategyCostOptimized)

	if d.SelectedModel != "gpt-4o" {
		t.Errorf("expected fallback to original, got %s", d.SelectedModel)
	}
	if d.Reason != "no learned data available" {
		t.Errorf("unexpected reason: %s", d.Reason)
	}
}

func TestAutoRouter_Decisions(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)
	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())

	router.Route("s1", "gpt-4o", StrategyCostOptimized)
	router.Route("s1", "gpt-4o", StrategyQualityFirst)

	decisions := router.Decisions()
	if len(decisions) != 2 {
		t.Fatalf("expected 2 decisions, got %d", len(decisions))
	}
}

// ---------------------------------------------------------------------------
// AdaptiveOptimizer tests
// ---------------------------------------------------------------------------

func newTestOptimizer() *AdaptiveOptimizer {
	policy := RoutingPolicy{Strategy: StrategyCostOptimized, QualityFloor: 0.80}
	guardrail := QualityGuardrail{MinQuality: 0.80, WindowSize: 5, FailureThreshold: 3}
	cfg := RouterConfig{QualityThreshold: 0.80}
	return NewAdaptiveOptimizer(policy, guardrail, cfg, adaptiveTestLogger())
}

func TestAdaptiveOptimizer_ObserveAndRecommend(t *testing.T) {
	ao := newTestOptimizer()

	// Feed enough observations to pass the guardrail window.
	for i := 0; i < 10; i++ {
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.95, LatencyMs: 200})
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o-mini", CostUSD: 0.003, QualityScore: 0.88, LatencyMs: 100})
	}

	d, err := ao.Recommend("s1", "gpt-4o")
	if err != nil {
		t.Fatal(err)
	}
	if d.SelectedModel != "gpt-4o-mini" {
		t.Errorf("expected gpt-4o-mini, got %s", d.SelectedModel)
	}
}

func TestAdaptiveOptimizer_GuardrailBlocks(t *testing.T) {
	ao := newTestOptimizer()

	// Record a low-quality cheap model — but fewer than WindowSize observations.
	for i := 0; i < 3; i++ {
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "bad-model", CostUSD: 0.001, QualityScore: 0.50, LatencyMs: 50})
	}
	for i := 0; i < 10; i++ {
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.95, LatencyMs: 200})
	}

	d, err := ao.Recommend("s1", "gpt-4o")
	if err != nil {
		t.Fatal(err)
	}
	// bad-model has too few observations for guardrail; gpt-4o is already original.
	if d.SelectedModel != "gpt-4o" {
		t.Errorf("expected guardrail to keep gpt-4o, got %s", d.SelectedModel)
	}
}

func TestAdaptiveOptimizer_GuardrailBlocksLowQuality(t *testing.T) {
	ao := newTestOptimizer()

	// Enough observations but low quality.
	for i := 0; i < 10; i++ {
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "cheap-bad", CostUSD: 0.001, QualityScore: 0.40, LatencyMs: 50})
		ao.Observe(LearningRecord{StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.10, QualityScore: 0.95, LatencyMs: 200})
	}

	d, err := ao.Recommend("s1", "gpt-4o")
	if err != nil {
		t.Fatal(err)
	}
	if d.SelectedModel != "gpt-4o" {
		t.Errorf("expected guardrail to reject cheap-bad, got %s", d.SelectedModel)
	}
}

func TestAdaptiveOptimizer_RecordSavingAndReport(t *testing.T) {
	ao := newTestOptimizer()

	ao.RecordSaving(SavingsEntry{
		StepID: "s1", OriginalModel: "gpt-4o", OptimizedModel: "gpt-4o-mini",
		OriginalCost: 0.10, OptimizedCost: 0.003,
	})
	ao.RecordSaving(SavingsEntry{
		StepID: "s2", OriginalModel: "gpt-4o", OptimizedModel: "gpt-4o-mini",
		OriginalCost: 0.08, OptimizedCost: 0.002,
	})

	report := ao.GenerateReport()
	if len(report.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(report.Entries))
	}
	if report.TotalSavedUSD <= 0 {
		t.Errorf("expected positive savings, got %f", report.TotalSavedUSD)
	}
	if report.SavingsPercent <= 0 || report.SavingsPercent > 100 {
		t.Errorf("unexpected savings percent: %f", report.SavingsPercent)
	}
	if report.GeneratedAt.IsZero() {
		t.Error("expected non-zero GeneratedAt")
	}
}

func TestAdaptiveOptimizer_EmptyReport(t *testing.T) {
	ao := newTestOptimizer()
	report := ao.GenerateReport()
	if len(report.Entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(report.Entries))
	}
	if report.SavingsPercent != 0 {
		t.Errorf("expected 0%% savings, got %f", report.SavingsPercent)
	}
}

func TestAdaptiveOptimizer_LearnerAndRouter(t *testing.T) {
	ao := newTestOptimizer()
	if ao.Learner() == nil {
		t.Error("expected non-nil learner")
	}
	if ao.Router() == nil {
		t.Error("expected non-nil router")
	}
}

func TestRoutingDecision_Timestamp(t *testing.T) {
	cl := NewCostLearner(adaptiveTestLogger())
	seedLearner(cl)
	router := NewAutoRouter(RouterConfig{QualityThreshold: 0.80}, cl, adaptiveTestLogger())

	before := time.Now().UTC().Add(-time.Second)
	d := router.Route("s1", "gpt-4o", StrategyCostOptimized)
	after := time.Now().UTC().Add(time.Second)

	if d.DecidedAt.Before(before) || d.DecidedAt.After(after) {
		t.Error("DecidedAt not within expected range")
	}
	if d.ID == "" {
		t.Error("expected non-empty decision ID")
	}
}

func TestSavingsEntry_SavedComputed(t *testing.T) {
	ao := newTestOptimizer()
	ao.RecordSaving(SavingsEntry{
		StepID: "s1", OriginalCost: 1.00, OptimizedCost: 0.25,
	})
	report := ao.GenerateReport()
	if report.Entries[0].SavedUSD != 0.75 {
		t.Errorf("expected saved 0.75, got %f", report.Entries[0].SavedUSD)
	}
}
