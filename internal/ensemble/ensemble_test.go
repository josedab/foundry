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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestJudgeVote_ValidResponse(t *testing.T) {
	t.Parallel()
	// Create a registry with a judge model that returns valid JSON
	logger := slog.Default()
	reg := llm.NewRegistry(logger)
	reg.Register(&mockProvider{
		name:   "test",
		models: []string{"model-a", "model-b", "judge-model"},
		responses: map[string]*llm.Response{
			"model-a":     {Content: "Answer A", Model: "model-a", Provider: "test", CostUSD: 0.01},
			"model-b":     {Content: "Answer B", Model: "model-b", Provider: "test", CostUSD: 0.02},
			"judge-model": {Content: `{"best": 1, "confidence": 0.9, "reasoning": "A is better"}`, Model: "judge-model", Provider: "test", CostUSD: 0.05},
		},
	})

	exec := NewExecutor(reg, logger)
	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
			{Model: "test/model-b", Weight: 1.0},
		},
		Strategy:   StrategyJudge,
		JudgeModel: "test/judge-model",
	}

	result, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test question"}},
		100, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Consensus != "Answer A" {
		t.Errorf("expected Answer A, got %s", result.Consensus)
	}
	if result.Confidence != 0.9 {
		t.Errorf("expected confidence 0.9, got %f", result.Confidence)
	}
}

func TestJudgeVote_InvalidJSON_FallbackToMajority(t *testing.T) {
	t.Parallel()
	logger := slog.Default()
	reg := llm.NewRegistry(logger)
	reg.Register(&mockProvider{
		name:   "test",
		models: []string{"model-a", "model-b", "model-c", "judge-model"},
		responses: map[string]*llm.Response{
			"model-a":     {Content: "Same", Model: "model-a", Provider: "test", CostUSD: 0.01},
			"model-b":     {Content: "Same", Model: "model-b", Provider: "test", CostUSD: 0.02},
			"model-c":     {Content: "Diff", Model: "model-c", Provider: "test", CostUSD: 0.03},
			"judge-model": {Content: "not valid json at all", Model: "judge-model", Provider: "test", CostUSD: 0.05},
		},
	})

	exec := NewExecutor(reg, logger)
	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
			{Model: "test/model-b", Weight: 1.0},
			{Model: "test/model-c", Weight: 1.0},
		},
		Strategy:   StrategyJudge,
		JudgeModel: "test/judge-model",
	}

	result, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should fallback to majority vote = "Same"
	if result.Consensus != "Same" {
		t.Errorf("expected Same (majority fallback), got %s", result.Consensus)
	}
}

func TestAllModelsFailed(t *testing.T) {
	t.Parallel()
	logger := slog.Default()
	reg := llm.NewRegistry(logger)
	reg.Register(&mockProvider{
		name:      "test",
		models:    []string{},
		responses: map[string]*llm.Response{},
	})

	exec := NewExecutor(reg, logger)
	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/nonexistent-a", Weight: 1.0},
			{Model: "test/nonexistent-b", Weight: 1.0},
		},
		Strategy: StrategyMajorityVote,
	}

	_, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err == nil {
		t.Error("expected error when all models fail")
	}
}

func TestRun_NoModels(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	config := &EnsembleConfig{
		Models:   []ModelWeight{},
		Strategy: StrategyMajorityVote,
	}

	_, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err == nil {
		t.Error("expected error for no models")
	}
}

func TestRun_DefaultStrategy(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
		},
		Strategy: "", // empty = defaults to majority_vote
	}

	result, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Strategy != StrategyMajorityVote {
		t.Errorf("expected majority_vote default, got %s", result.Strategy)
	}
}

func TestCostAggregation(t *testing.T) {
	t.Parallel()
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
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := 0.01 + 0.02 + 0.03
	if result.TotalCost != expected {
		t.Errorf("expected total cost %f, got %f", expected, result.TotalCost)
	}
}

func TestMakeStepHandler(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	handler := exec.MakeStepHandler()
	if handler == nil {
		t.Fatal("expected non-nil handler")
	}

	config := map[string]interface{}{
		"strategy": "majority_vote",
		"models":   []interface{}{"test/model-a", "test/model-b"},
		"prompt":   "What is the capital of France?",
	}

	result, err := handler(context.Background(), config, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Consensus == "" {
		t.Error("expected non-empty consensus")
	}
}

func TestMakeStepHandler_WithInput(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())
	handler := exec.MakeStepHandler()

	config := map[string]interface{}{
		"strategy": "majority_vote",
		"models":   []interface{}{"test/model-a"},
	}

	input := []byte(`{"content": "test question"}`)
	result, err := handler(context.Background(), config, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestMakeStepHandler_NoMessages(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())
	handler := exec.MakeStepHandler()

	config := map[string]interface{}{
		"strategy": "majority_vote",
		"models":   []interface{}{"test/model-a"},
	}

	_, err := handler(context.Background(), config, nil)
	if err == nil {
		t.Error("expected error for no messages")
	}
}

func TestMajorityVote_AllUnique(t *testing.T) {
	t.Parallel()
	responses := []ModelResponse{
		{Model: "a", Content: "Unique A"},
		{Model: "b", Content: "Unique B"},
		{Model: "c", Content: "Unique C"},
	}
	consensus, confidence, err := majorityVote(responses)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consensus == "" {
		t.Error("expected non-empty consensus")
	}
	expectedConfidence := 1.0 / 3.0
	if confidence != expectedConfidence {
		t.Errorf("expected confidence %f, got %f", expectedConfidence, confidence)
	}
}

func TestWeightedVote_DefaultWeights(t *testing.T) {
	t.Parallel()
	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "a", Weight: 0},
			{Model: "b", Weight: 0},
		},
	}
	responses := []ModelResponse{
		{Model: "a", Content: "Same"},
		{Model: "b", Content: "Same"},
	}
	consensus, _, err := weightedVote(config, responses)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if consensus != "Same" {
		t.Errorf("expected Same, got %s", consensus)
	}
}

func TestJudgeVote_MissingJudgeModel(t *testing.T) {
	t.Parallel()
	reg := setupTestRegistry()
	exec := NewExecutor(reg, slog.Default())

	config := &EnsembleConfig{
		Models: []ModelWeight{
			{Model: "test/model-a", Weight: 1.0},
		},
		Strategy:   StrategyJudge,
		JudgeModel: "",
	}

	_, err := exec.Run(context.Background(), config,
		[]llm.Message{{Role: "user", Content: "test"}},
		100, 0.0)
	if err == nil {
		t.Error("expected error for missing judge_model")
	}
}

func TestValidate_NegativeWeight(t *testing.T) {
	t.Parallel()
	config := EnsembleConfig{
		Strategy: StrategyMajorityVote,
		Models:   []ModelWeight{{Model: "m1", Weight: -1.0}},
	}
	err := config.Validate()
	if err == nil {
		t.Error("expected error for negative weight")
	}
}

func TestValidate_EmptyModelName(t *testing.T) {
	t.Parallel()
	config := EnsembleConfig{
		Strategy: StrategyMajorityVote,
		Models:   []ModelWeight{{Model: "", Weight: 1.0}},
	}
	err := config.Validate()
	if err == nil {
		t.Error("expected error for empty model name")
	}
}

func TestParseConfig_Timeout(t *testing.T) {
	t.Parallel()
	config := map[string]interface{}{
		"models":  []interface{}{"model-a"},
		"timeout": "5s",
	}
	ec, err := ParseConfig(config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ec.Timeout != 5*1e9 {
		t.Errorf("expected 5s timeout, got %v", ec.Timeout)
	}
}

func TestParseConfig_InvalidModelEntry(t *testing.T) {
	t.Parallel()
	_, err := ParseConfig(map[string]interface{}{
		"models": []interface{}{42},
	})
	if err == nil {
		t.Error("expected error for invalid model entry type")
	}
}

func TestParseConfig_EmptyModelName(t *testing.T) {
	t.Parallel()
	_, err := ParseConfig(map[string]interface{}{
		"models": []interface{}{
			map[string]interface{}{"model": "", "weight": 1.0},
		},
	})
	if err == nil {
		t.Error("expected error for empty model name")
	}
}
