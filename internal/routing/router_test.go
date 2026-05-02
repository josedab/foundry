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
