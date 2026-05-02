package routing

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func TestCostPredictor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	p := NewCostPredictor(logger)

	p.Record("openai.chat", "gpt-4o", 100, 50, 0.0075)
	p.Record("openai.chat", "gpt-4o", 200, 100, 0.015)

	predicted := p.Predict("openai.chat", "gpt-4o", 150)
	if predicted <= 0 {
		t.Errorf("expected positive prediction, got %f", predicted)
	}

	avg := p.AverageCost("openai.chat", "gpt-4o")
	if avg <= 0 {
		t.Errorf("expected positive average, got %f", avg)
	}

	zero := p.Predict("openai.chat", "unknown-model", 100)
	if zero != 0 {
		t.Errorf("expected 0 for unknown model, got %f", zero)
	}
}

func TestRouterSelectModel(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterDefaults()

	tests := []struct {
		name      string
		policy    RoutingPolicy
		budget    float64
		total     float64
		wantErr   bool
	}{
		{"balanced full budget", PolicyBalanced, 10.0, 10.0, false},
		{"cost optimized low budget", PolicyCostOptimized, 0.1, 10.0, false},
		{"quality first full budget", PolicyQualityFirst, 10.0, 10.0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := RoutingConfig{
				Policy:           tt.policy,
				BudgetThresholds: []float64{0.8, 0.5, 0.2},
				PreferredModels:  []string{"gpt-4o", "gpt-4o-mini", "gpt-3.5-turbo"},
				FallbackChain:    []string{"llama3"},
				QualityThreshold: 0.5,
			}
			model, err := router.SelectModel(context.Background(), cfg, "openai.chat", tt.budget, tt.total)
			if (err != nil) != tt.wantErr {
				t.Errorf("SelectModel() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && model == "" {
				t.Error("expected non-empty model selection")
			}
		})
	}
}

func TestParseRoutingPolicy(t *testing.T) {
	tests := []struct {
		input   string
		want    RoutingPolicy
		wantErr bool
	}{
		{"cost_optimized", PolicyCostOptimized, false},
		{"quality_first", PolicyQualityFirst, false},
		{"balanced", PolicyBalanced, false},
		{"", PolicyBalanced, false},
		{"invalid", "", true},
	}
	for _, tt := range tests {
		got, err := ParseRoutingPolicy(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseRoutingPolicy(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
		}
		if got != tt.want {
			t.Errorf("ParseRoutingPolicy(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestBudgetBasedTierDowngrade(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterDefaults()

	cfg := RoutingConfig{
		Policy:           PolicyCostOptimized,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"gpt-4o", "gpt-4o-mini", "gpt-3.5-turbo", "llama3"},
		QualityThreshold: 0.0,
	}

	// With 10% budget remaining (< 0.2 threshold), should pick local tier
	model, err := router.SelectModel(context.Background(), cfg, "openai.chat", 1.0, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	info, ok := router.GetModelInfo(model)
	if !ok {
		t.Fatalf("model %s not found", model)
	}
	if info.Tier < TierLocal {
		t.Errorf("expected local tier (or higher numeric), got tier %d for model %s", info.Tier, model)
	}
}

func TestSelectCheapest_QualityThresholdFiltering(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterModel(ModelInfo{Name: "low-quality", Provider: "test", Tier: TierEconomy, InputPer1K: 0.0001, OutputPer1K: 0.0002, QualityScore: 0.3})
	router.RegisterModel(ModelInfo{Name: "high-quality", Provider: "test", Tier: TierPremium, InputPer1K: 0.01, OutputPer1K: 0.03, QualityScore: 0.9})

	cfg := RoutingConfig{
		Policy:           PolicyCostOptimized,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"low-quality", "high-quality"},
		QualityThreshold: 0.5, // filters out low-quality
	}

	model, err := router.SelectModel(context.Background(), cfg, "test", 10.0, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model != "high-quality" {
		t.Errorf("expected high-quality (low-quality filtered), got %s", model)
	}
}

func TestSelectCheapest_AllExceedBudget(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterModel(ModelInfo{Name: "expensive", Provider: "test", Tier: TierPremium, InputPer1K: 1.0, OutputPer1K: 2.0, QualityScore: 0.9})

	cfg := RoutingConfig{
		Policy:           PolicyCostOptimized,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"expensive"},
		QualityThreshold: 0.0,
	}

	// Budget is tiny — model cost will exceed it but fallbackToAny will return it
	model, err := router.SelectModel(context.Background(), cfg, "test", 0.000001, 0.00001)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// fallbackToAny returns the only available model
	if model != "expensive" {
		t.Errorf("expected fallback to 'expensive', got %s", model)
	}
}

func TestSelectHighestQuality_TiedQualityUsesOrder(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterModel(ModelInfo{Name: "model-a", Provider: "test", Tier: TierPremium, InputPer1K: 0.01, OutputPer1K: 0.03, QualityScore: 0.95})
	router.RegisterModel(ModelInfo{Name: "model-b", Provider: "test", Tier: TierPremium, InputPer1K: 0.001, OutputPer1K: 0.003, QualityScore: 0.95})

	cfg := RoutingConfig{
		Policy:           PolicyQualityFirst,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"model-a", "model-b"},
		QualityThreshold: 0.5,
	}

	model, err := router.SelectModel(context.Background(), cfg, "test", 10.0, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Both have same quality, first one wins (model-a encountered first in candidates)
	if model != "model-a" {
		t.Errorf("expected model-a (first with tied quality), got %s", model)
	}
}

func TestSelectBalanced_WeightedScoring(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)

	// Cheap but low quality
	router.RegisterModel(ModelInfo{Name: "cheap", Provider: "test", Tier: TierEconomy, InputPer1K: 0.0001, OutputPer1K: 0.0002, QualityScore: 0.6})
	// Expensive but high quality
	router.RegisterModel(ModelInfo{Name: "premium", Provider: "test", Tier: TierPremium, InputPer1K: 0.01, OutputPer1K: 0.03, QualityScore: 0.95})

	cfg := RoutingConfig{
		Policy:           PolicyBalanced,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"cheap", "premium"},
		QualityThreshold: 0.5,
	}

	model, err := router.SelectModel(context.Background(), cfg, "test", 10.0, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Balanced scoring: cheap has low quality (0.6*0.6 + ~0.4*1.0 ≈ 0.76)
	// premium has high quality (0.95*0.6 + ~0.4*costPenalty)
	// premium should win due to 60% quality weight
	if model != "premium" {
		t.Errorf("expected premium (quality weighted), got %s", model)
	}
}

func TestSelectBalanced_ZeroPredictedCost(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)

	// Local model with zero cost
	router.RegisterModel(ModelInfo{Name: "local", Provider: "ollama", Tier: TierLocal, InputPer1K: 0, OutputPer1K: 0, QualityScore: 0.6})

	cfg := RoutingConfig{
		Policy:           PolicyBalanced,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"local"},
		QualityThreshold: 0.0,
	}

	// Very low budget forces local tier
	model, err := router.SelectModel(context.Background(), cfg, "test", 0.01, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model != "local" {
		t.Errorf("expected local model, got %s", model)
	}
}

func TestModelInfo_EstimatedCost(t *testing.T) {
	info := ModelInfo{InputPer1K: 0.0025, OutputPer1K: 0.01}
	cost := info.EstimatedCost(1000, 1000)
	expected := 0.0025 + 0.01
	if cost != expected {
		t.Errorf("expected %f, got %f", expected, cost)
	}

	zeroCost := info.EstimatedCost(0, 0)
	if zeroCost != 0 {
		t.Errorf("expected 0 for zero tokens, got %f", zeroCost)
	}
}

func TestRouter_EmptyModelList(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)

	cfg := RoutingConfig{
		Policy: PolicyBalanced,
	}

	_, err := router.SelectModel(context.Background(), cfg, "test", 10.0, 10.0)
	if err == nil {
		t.Fatal("expected error for empty model list")
	}
}

func TestRouter_FallbackToAny(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterModel(ModelInfo{Name: "fallback-model", Provider: "test", Tier: TierLocal, QualityScore: 0.1})

	cfg := RoutingConfig{
		Policy:           PolicyCostOptimized,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		PreferredModels:  []string{"nonexistent"},
		FallbackChain:    []string{"fallback-model"},
		QualityThreshold: 0.99, // nothing meets this
	}

	model, err := router.SelectModel(context.Background(), cfg, "test", 10.0, 10.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model != "fallback-model" {
		t.Errorf("expected fallback-model, got %s", model)
	}
}

func TestCostPredictor_HistoryTruncation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	p := NewCostPredictor(logger)

	for i := 0; i < 1100; i++ {
		p.Record("handler", "model", 100, 50, 0.01)
	}

	p.mu.RLock()
	defer p.mu.RUnlock()
	records := p.history["handler:model"]
	if len(records) > 1000 {
		t.Errorf("expected history truncated to 1000, got %d", len(records))
	}
}
