package eval

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/llm"
)

// benchMockProvider implements llm.LLMProvider for benchmark tests.
type benchMockProvider struct {
	responses map[string]string
	latency   float64
	cost      float64
}

func (m *benchMockProvider) Name() llm.Provider   { return "bench-mock" }
func (m *benchMockProvider) Models() []string      { return []string{"bench-mock/model-a", "bench-mock/model-b"} }
func (m *benchMockProvider) Call(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	content, ok := m.responses[req.Model]
	if !ok {
		content = "default response"
	}
	return &llm.Response{
		Content:  content,
		Provider: "bench-mock",
		Model:    req.Model,
		Latency:  m.latency,
		CostUSD:  m.cost,
	}, nil
}
func (m *benchMockProvider) CallStream(ctx context.Context, req *llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	return m.Call(ctx, req)
}

func newBenchRegistry(t *testing.T, responses map[string]string, latency, cost float64) *llm.Registry {
	t.Helper()
	reg := llm.NewRegistry(slog.Default())
	reg.Register(&benchMockProvider{
		responses: responses,
		latency:   latency,
		cost:      cost,
	})
	return reg
}

func TestBenchmarkRun(t *testing.T) {
	t.Parallel()

	reg := newBenchRegistry(t, map[string]string{
		"model-a": "the cat sat on the mat",
		"model-b": "a dog is in the yard",
	}, 0.5, 0.01)

	b := NewBenchmark(reg, slog.Default())
	result, err := b.Run(context.Background(), &BenchmarkConfig{
		Dataset: []DatasetEntry{
			{ID: "1", Input: "describe an animal", ExpectedOutput: "the cat sat on the mat"},
		},
		Models: []string{"bench-mock/model-a", "bench-mock/model-b"},
		Metrics: []MetricConfig{
			{Type: MetricBLEU, Weight: 1.0},
		},
		Concurrency: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Scores) != 2 {
		t.Fatalf("expected 2 model scores, got %d", len(result.Scores))
	}
	if len(result.Rankings) != 2 {
		t.Fatalf("expected 2 rankings, got %d", len(result.Rankings))
	}
	// Model A should rank higher (exact match with reference).
	if result.Rankings[0] != "bench-mock/model-a" {
		t.Errorf("expected model-a to rank first, got %s", result.Rankings[0])
	}
}

func TestBenchmarkValidation(t *testing.T) {
	t.Parallel()

	reg := newBenchRegistry(t, nil, 0, 0)
	b := NewBenchmark(reg, slog.Default())

	tests := []struct {
		name   string
		config BenchmarkConfig
	}{
		{"no models", BenchmarkConfig{
			Dataset: []DatasetEntry{{ID: "1", Input: "x", ExpectedOutput: "y"}},
			Metrics: []MetricConfig{{Type: MetricBLEU}},
		}},
		{"no dataset", BenchmarkConfig{
			Models:  []string{"bench-mock/model-a"},
			Metrics: []MetricConfig{{Type: MetricBLEU}},
		}},
		{"no metrics", BenchmarkConfig{
			Dataset: []DatasetEntry{{ID: "1", Input: "x", ExpectedOutput: "y"}},
			Models:  []string{"bench-mock/model-a"},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := b.Run(context.Background(), &tc.config)
			if err == nil {
				t.Error("expected validation error")
			}
		})
	}
}

func TestComputePareto(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "cheap-fast", OverallScore: 0.6, AvgCost: 0.01, AvgLatency: 0.1},
		{Model: "expensive-good", OverallScore: 0.95, AvgCost: 0.10, AvgLatency: 1.0},
		{Model: "dominated", OverallScore: 0.5, AvgCost: 0.10, AvgLatency: 1.0},
	}

	result := ComputePareto(scores)
	if result == nil {
		t.Fatal("expected non-nil pareto result")
	}
	if len(result.Points) != 3 {
		t.Fatalf("expected 3 points, got %d", len(result.Points))
	}

	frontierModels := make(map[string]bool)
	for _, p := range result.Frontier {
		frontierModels[p.Model] = true
	}
	if !frontierModels["cheap-fast"] {
		t.Error("cheap-fast should be on frontier")
	}
	if !frontierModels["expensive-good"] {
		t.Error("expensive-good should be on frontier")
	}
	if frontierModels["dominated"] {
		t.Error("dominated should not be on frontier")
	}
}

func TestComputeParetoSingleModel(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "only", OverallScore: 0.8, AvgCost: 0.05, AvgLatency: 0.5},
	}
	result := ComputePareto(scores)
	if len(result.Frontier) != 1 {
		t.Errorf("single model should be on frontier, got %d frontier points", len(result.Frontier))
	}
}

func TestAutoRecommend(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "cheap", OverallScore: 0.6, AvgCost: 0.01, AvgLatency: 0.1},
		{Model: "mid", OverallScore: 0.8, AvgCost: 0.05, AvgLatency: 0.5},
		{Model: "premium", OverallScore: 0.95, AvgCost: 0.10, AvgLatency: 1.0},
	}

	rec, err := AutoRecommend(scores, 0.06, 0.7, 0.6)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Model != "mid" {
		t.Errorf("expected 'mid' model, got %s", rec.Model)
	}
}

func TestAutoRecommendNoConstraintsMet(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "only", OverallScore: 0.5, AvgCost: 1.0, AvgLatency: 5.0},
	}

	rec, err := AutoRecommend(scores, 0.01, 0.9, 0.1)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Model != "only" {
		t.Errorf("expected 'only' as fallback, got %s", rec.Model)
	}
	if rec.Reasoning == "" {
		t.Error("expected reasoning for fallback recommendation")
	}
}

func TestAutoRecommendEmpty(t *testing.T) {
	t.Parallel()

	_, err := AutoRecommend(nil, 0, 0, 0)
	if err == nil {
		t.Error("expected error for empty scores")
	}
}

func TestComputeRankings(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "low", OverallScore: 0.3},
		{Model: "high", OverallScore: 0.9},
		{Model: "mid", OverallScore: 0.6},
	}
	rankings := computeRankings(scores)
	if rankings[0] != "high" || rankings[1] != "mid" || rankings[2] != "low" {
		t.Errorf("unexpected ranking order: %v", rankings)
	}
}

func TestBenchmarkMultipleEntries(t *testing.T) {
	t.Parallel()

	reg := newBenchRegistry(t, map[string]string{
		"model-a": "hello world",
	}, 0.2, 0.005)

	b := NewBenchmark(reg, slog.Default())
	result, err := b.Run(context.Background(), &BenchmarkConfig{
		Dataset: []DatasetEntry{
			{ID: "1", Input: "greet", ExpectedOutput: "hello world"},
			{ID: "2", Input: "greet again", ExpectedOutput: "hello world"},
		},
		Models: []string{"bench-mock/model-a"},
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Scores[0].EntryResults) != 2 {
		t.Errorf("expected 2 entry results, got %d", len(result.Scores[0].EntryResults))
	}
	if result.Scores[0].OverallScore != 1.0 {
		t.Errorf("expected perfect score for exact match, got %f", result.Scores[0].OverallScore)
	}
}

func TestDominates(t *testing.T) {
	t.Parallel()

	a := ParetoPoint{Quality: 0.9, Cost: 0.01, Latency: 0.1}
	b := ParetoPoint{Quality: 0.8, Cost: 0.02, Latency: 0.2}

	if !dominates(a, b) {
		t.Error("a should dominate b")
	}
	if dominates(b, a) {
		t.Error("b should not dominate a")
	}

	// Equal points should not dominate each other.
	c := ParetoPoint{Quality: 0.9, Cost: 0.01, Latency: 0.1}
	if dominates(a, c) {
		t.Error("equal points should not dominate")
	}
}

func TestAutoRecommendHighQuality(t *testing.T) {
	t.Parallel()

	scores := []ModelScore{
		{Model: "a", OverallScore: 0.7, AvgCost: 0.01, AvgLatency: 0.1},
		{Model: "b", OverallScore: 0.9, AvgCost: 0.05, AvgLatency: 0.5},
	}

	// No cost/latency constraints, just minimum quality.
	rec, err := AutoRecommend(scores, 0, 0.8, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Model != "b" {
		t.Errorf("expected model 'b', got %s", rec.Model)
	}
}

func TestNewBenchmark(t *testing.T) {
	t.Parallel()
	reg := llm.NewRegistry(slog.Default())
	b := NewBenchmark(reg, slog.Default())
	if b == nil {
		t.Fatal("expected non-nil benchmark")
	}
}

// Suppress unused import warning.
var _ = fmt.Sprintf
