package optimizer

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

func newTestStore(t *testing.T) store.Store {
	t.Helper()
	s, err := store.NewSQLiteStore("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("creating test store: %v", err)
	}
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	return s
}

func TestRecordAndDistribution(t *testing.T) {
	s := newTestStore(t)
	defer s.Close()

	pe := NewPredictiveEngine(s, slog.Default())

	for i := 0; i < 100; i++ {
		pe.RecordCost(CostRecord{
			WorkflowID: "wf-1",
			StepID:     "step-1",
			CostUSD:    0.01 * float64(i%10+1),
			Timestamp:  time.Now().Add(-time.Duration(i) * time.Minute),
		})
	}

	dist := pe.GetCostDistribution("wf-1")
	if dist.Count != 100 {
		t.Fatalf("expected 100 records, got %d", dist.Count)
	}
	if dist.Mean <= 0 {
		t.Fatal("mean should be positive")
	}
	if dist.P50 <= 0 {
		t.Fatal("p50 should be positive")
	}
	if dist.P99 < dist.P50 {
		t.Fatal("p99 should be >= p50")
	}
}

func TestAggregateCosts(t *testing.T) {
	s := newTestStore(t)
	defer s.Close()

	pe := NewPredictiveEngine(s, slog.Default())

	pe.RecordCost(CostRecord{WorkflowID: "wf-1", StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.05, Timestamp: time.Now()})
	pe.RecordCost(CostRecord{WorkflowID: "wf-1", StepID: "s2", ModelUsed: "gpt-4o-mini", CostUSD: 0.01, Timestamp: time.Now()})
	pe.RecordCost(CostRecord{WorkflowID: "wf-2", StepID: "s1", ModelUsed: "gpt-4o", CostUSD: 0.03, Timestamp: time.Now()})

	agg := pe.AggregateCosts()
	if agg.Total < 0.089 || agg.Total > 0.091 {
		t.Fatalf("expected total ~0.09, got %f", agg.Total)
	}
	if agg.ByWorkflow["wf-1"] < 0.059 || agg.ByWorkflow["wf-1"] > 0.061 {
		t.Fatalf("expected wf-1 cost ~0.06, got %f", agg.ByWorkflow["wf-1"])
	}
	if agg.ByModel["gpt-4o"] < 0.079 || agg.ByModel["gpt-4o"] > 0.081 {
		t.Fatalf("expected gpt-4o cost ~0.08, got %f", agg.ByModel["gpt-4o"])
	}
}

func TestDetectAnomalies(t *testing.T) {
	s := newTestStore(t)
	defer s.Close()

	pe := NewPredictiveEngine(s, slog.Default())

	// Normal costs
	for i := 0; i < 50; i++ {
		pe.RecordCost(CostRecord{WorkflowID: "wf-1", StepID: "s1", CostUSD: 0.01})
	}
	// Spike
	pe.RecordCost(CostRecord{WorkflowID: "wf-1", StepID: "s1", CostUSD: 0.50})

	anomalies := pe.DetectAnomalies("wf-1", 2.0)
	if len(anomalies) == 0 {
		t.Fatal("expected at least one anomaly")
	}
	if anomalies[0].Type != "cost_spike" {
		t.Fatalf("expected cost_spike, got %s", anomalies[0].Type)
	}
}

func TestSimulateWhatIf(t *testing.T) {
	s := newTestStore(t)
	defer s.Close()

	// Create a workflow
	wf := model.NewWorkflow("test-wf", "1.0", []model.Step{
		{ID: "s1", Name: "Step 1", Type: "inference", Handler: "openai/chat",
			Config: map[string]interface{}{"model": "gpt-4o"},
			CostModel: &model.CostModel{EstimatedCostUSD: 0.05}},
		{ID: "s2", Name: "Step 2", Type: "cpu", Handler: "internal/process",
			CostModel: &model.CostModel{EstimatedCostUSD: 0.001}},
	})
	if err := s.CreateWorkflow(context.Background(), wf); err != nil {
		t.Fatalf("creating workflow: %v", err)
	}

	pe := NewPredictiveEngine(s, slog.Default())

	// Record some history
	for i := 0; i < 20; i++ {
		pe.RecordCost(CostRecord{WorkflowID: wf.ID, StepID: "s1", CostUSD: 0.05})
		pe.RecordCost(CostRecord{WorkflowID: wf.ID, StepID: "s2", CostUSD: 0.001})
	}

	scenario := WhatIfScenario{
		Name: "Model downgrade",
		Changes: []WhatIfChange{
			{StepID: "s1", ChangeType: "model_swap", FromValue: "gpt-4o", ToValue: "gpt-4o-mini"},
		},
	}

	result, err := pe.SimulateWhatIf(context.Background(), wf.ID, scenario)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.CostSaving <= 0 {
		t.Fatal("expected positive cost saving from model downgrade")
	}
	if result.SavingPercent <= 0 {
		t.Fatal("expected positive saving percent")
	}
}

func TestPercentile(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	p50 := percentile(values, 50)
	if p50 != 5.5 {
		t.Fatalf("expected p50=5.5, got %f", p50)
	}

	p0 := percentile(values, 0)
	if p0 != 1 {
		t.Fatalf("expected p0=1, got %f", p0)
	}

	p100 := percentile(values, 100)
	if p100 != 10 {
		t.Fatalf("expected p100=10, got %f", p100)
	}
}
