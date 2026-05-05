package observability

import (
	"testing"
	"time"
)

func TestTraceStore_Record(t *testing.T) {
	store := NewTraceStore(nil)
	store.Record(PromptTrace{
		ExecutionID: "e1", StepID: "s1",
		Provider: "openai", Model: "gpt-4o",
		Prompt: "hello", Completion: "world",
		InputTokens: 10, OutputTokens: 20,
		CostUSD: 0.001, LatencyMs: 500,
	})

	traces := store.GetTraces("e1", 10)
	if len(traces) != 1 {
		t.Fatalf("expected 1 trace, got %d", len(traces))
	}
	if traces[0].Model != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", traces[0].Model)
	}
}

func TestTraceStore_GetTokenHeatmap(t *testing.T) {
	store := NewTraceStore(nil)
	for i := 0; i < 5; i++ {
		store.Record(PromptTrace{
			Provider: "openai", Model: "gpt-4o",
			InputTokens: 100, OutputTokens: 50,
			CostUSD: 0.01,
		})
	}

	heatmap := store.GetTokenHeatmap(time.Now().Add(-1 * time.Hour))
	if len(heatmap) == 0 {
		t.Error("expected non-empty heatmap")
	}
}

func TestTraceStore_CostWaterfall(t *testing.T) {
	store := NewTraceStore(nil)
	store.Record(PromptTrace{ExecutionID: "e1", StepID: "s1", Model: "gpt-4o", CostUSD: 0.05})
	store.Record(PromptTrace{ExecutionID: "e1", StepID: "s2", Model: "gpt-4o-mini", CostUSD: 0.01})

	waterfall := store.GetCostWaterfall("e1")
	if len(waterfall) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(waterfall))
	}
	const tolerance = 1e-9
	if abs(waterfall[1].Cumulative-0.06) > tolerance {
		t.Errorf("expected cumulative ~0.06, got %f", waterfall[1].Cumulative)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func TestTraceStore_DetectAnomalies(t *testing.T) {
	store := NewTraceStore(nil)
	// Add normal traces
	for i := 0; i < 20; i++ {
		store.Record(PromptTrace{Model: "gpt-4o", CostUSD: 0.01})
	}
	// Add anomalous trace
	store.Record(PromptTrace{
		ExecutionID: "anomaly", StepID: "s1",
		Model: "gpt-4o", CostUSD: 1.0,
	})

	anomalies := store.DetectAnomalies()
	if len(anomalies) == 0 {
		t.Error("expected at least one anomaly detected")
	}
}

func TestSanitizeProvider(t *testing.T) {
	tests := []struct{ input, expected string }{
		{"openai", "openai"},
		{"anthropic", "anthropic"},
		{"unknown", "other"},
	}
	for _, tt := range tests {
		got := SanitizeProvider(tt.input)
		if got != tt.expected {
			t.Errorf("SanitizeProvider(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}
