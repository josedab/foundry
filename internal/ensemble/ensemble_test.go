package ensemble

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/llm"
)

// mockProvider implements llm.LLMProvider for testing.
type mockProvider struct {
	name      llm.Provider
	models    []string
	responses map[string]*llm.Response
}

func (m *mockProvider) Name() llm.Provider { return m.name }
func (m *mockProvider) Models() []string    { return m.models }
func (m *mockProvider) Call(_ context.Context, req *llm.Request) (*llm.Response, error) {
	if r, ok := m.responses[req.Model]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("unknown model: %s", req.Model)
}
func (m *mockProvider) CallStream(ctx context.Context, req *llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	return m.Call(ctx, req)
}

func setupTestRegistry() *llm.Registry {
	logger := slog.Default()
	reg := llm.NewRegistry(logger)
	reg.Register(&mockProvider{
		name:   "test",
		models: []string{"model-a", "model-b", "model-c"},
		responses: map[string]*llm.Response{
			"model-a": {Content: "Paris", Model: "model-a", Provider: "test", CostUSD: 0.01},
			"model-b": {Content: "Paris", Model: "model-b", Provider: "test", CostUSD: 0.02},
			"model-c": {Content: "London", Model: "model-c", Provider: "test", CostUSD: 0.03},
		},
	})
	return reg
}

func TestMajorityVote(t *testing.T) {
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
			{Model: "test/model-b", Weight: 1.0},
			{Model: "test/model-c", Weight: 1.0},
		},
		Strategy: StrategyMajorityVote,
	}

	result, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "What is the capital of France?"}},
		100, 0.0)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Consensus != "Paris" {
		t.Errorf("expected Paris, got %s", result.Consensus)
	}
	if len(result.Responses) != 3 {
		t.Errorf("expected 3 responses, got %d", len(result.Responses))
	}
	if result.TotalCost != 0.06 {
		t.Errorf("expected total cost 0.06, got %f", result.TotalCost)
	}
	if result.Confidence < 0.6 {
		t.Errorf("expected confidence >= 0.6, got %f", result.Confidence)
	}
}

func TestWeightedVote(t *testing.T) {
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	// Give London model higher weight
	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
			{Model: "test/model-b", Weight: 1.0},
			{Model: "test/model-c", Weight: 5.0},
		},
		Strategy: StrategyWeighted,
	}

	result, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "What is the capital of France?"}},
		100, 0.0)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Consensus != "London" {
		t.Errorf("expected London (higher weight), got %s", result.Consensus)
	}
}

func TestParseConfig(t *testing.T) {
	config := map[string]interface{}{
		"strategy":    "majority_vote",
		"judge_model": "gpt-4o",
		"models": []interface{}{
			"model-a",
			map[string]interface{}{"model": "model-b", "weight": 2.0},
		},
	}

	ec, err := ParseConfig(config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ec.Strategy != StrategyMajorityVote {
		t.Errorf("expected majority_vote, got %s", ec.Strategy)
	}
	if len(ec.Models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(ec.Models))
	}
	if ec.Models[1].Weight != 2.0 {
		t.Errorf("expected weight 2.0, got %f", ec.Models[1].Weight)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  EnsembleConfig
		wantErr bool
	}{
		{
			name:    "empty models",
			config:  EnsembleConfig{Strategy: StrategyMajorityVote},
			wantErr: true,
		},
		{
			name: "unknown strategy",
			config: EnsembleConfig{
				Strategy: "unknown",
				Models:   []ModelWeight{{Model: "m1"}},
			},
			wantErr: true,
		},
		{
			name: "judge without judge_model",
			config: EnsembleConfig{
				Strategy: StrategyJudge,
				Models:   []ModelWeight{{Model: "m1"}},
			},
			wantErr: true,
		},
		{
			name: "valid config",
			config: EnsembleConfig{
				Strategy: StrategyMajorityVote,
				Models:   []ModelWeight{{Model: "m1", Weight: 1.0}},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseConfigErrors(t *testing.T) {
	_, err := ParseConfig(map[string]interface{}{})
	if err == nil {
		t.Error("expected error for missing models")
	}

	_, err = ParseConfig(map[string]interface{}{
		"models": "not-a-list",
	})
	if err == nil {
		t.Error("expected error for non-list models")
	}
}
