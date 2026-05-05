package routing

import (
	"testing"
	"time"
)

func TestRoutingTable_BuildTable(t *testing.T) {
	table := NewRoutingTable(nil)

	// Add records for two models
	for i := 0; i < 10; i++ {
		table.Record(RoutingRecord{
			StepType: "inference", Handler: "openai.chat", ModelUsed: "gpt-4o",
			CostUSD: 0.05, QualityScore: 0.95, LatencyMs: 2000, Success: true,
			RecordedAt: time.Now(),
		})
		table.Record(RoutingRecord{
			StepType: "inference", Handler: "openai.chat", ModelUsed: "gpt-4o-mini",
			CostUSD: 0.005, QualityScore: 0.80, LatencyMs: 1000, Success: true,
			RecordedAt: time.Now(),
		})
	}

	entries := table.BuildTable()
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}

	var recommended int
	for _, e := range entries {
		if e.Recommended {
			recommended++
		}
		if e.SampleCount != 10 {
			t.Errorf("expected 10 samples for %s, got %d", e.Model, e.SampleCount)
		}
	}
	if recommended != 1 {
		t.Errorf("expected 1 recommended model, got %d", recommended)
	}
}

func TestRoutingTable_ComputeSavings(t *testing.T) {
	table := NewRoutingTable(nil)

	// Expensive model
	table.Record(RoutingRecord{
		StepType: "inference", Handler: "openai.chat", ModelUsed: "gpt-4o",
		CostUSD: 0.10, QualityScore: 0.95, Success: true, RecordedAt: time.Now(),
	})
	// Cheap model
	table.Record(RoutingRecord{
		StepType: "inference", Handler: "openai.chat", ModelUsed: "gpt-4o-mini",
		CostUSD: 0.01, QualityScore: 0.80, Success: true, RecordedAt: time.Now(),
	})

	savings := table.ComputeSavings()
	if savings.TotalSaved <= 0 {
		t.Error("expected positive savings")
	}
	if savings.SavingsPercent <= 0 {
		t.Errorf("expected positive savings percent, got %f", savings.SavingsPercent)
	}
}
