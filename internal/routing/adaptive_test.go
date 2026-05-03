package routing

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func TestAdaptiveRouter_SelectModel(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	router.RegisterDefaults()

	adaptive := NewAdaptiveRouter(router, logger, DefaultAdaptiveConfig())

	models := []string{"gpt-4o", "gpt-4o-mini", "gpt-3.5-turbo"}
	for _, m := range models {
		adaptive.RegisterModel(m)
	}

	// With no data, should select randomly from candidates
	selected, err := adaptive.SelectModel(context.Background(), models, 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	found := false
	for _, m := range models {
		if m == selected {
			found = true
		}
	}
	if !found {
		t.Fatalf("selected model %s not in candidates", selected)
	}
}

func TestAdaptiveRouter_LearnsFromOutcomes(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)

	adaptive := NewAdaptiveRouter(router, logger, DefaultAdaptiveConfig())

	adaptive.RegisterModel("cheap-good")
	adaptive.RegisterModel("expensive-bad")

	// Record many successes for cheap-good
	for i := 0; i < 50; i++ {
		adaptive.RecordOutcome("cheap-good", 0.001, 100, 0.95, true)
	}

	// Record many failures for expensive-bad
	for i := 0; i < 50; i++ {
		adaptive.RecordOutcome("expensive-bad", 0.10, 5000, 0.2, false)
	}

	// Over many selections, cheap-good should be selected more often
	cheapCount := 0
	for i := 0; i < 100; i++ {
		selected, _ := adaptive.SelectModel(context.Background(), []string{"cheap-good", "expensive-bad"}, 0, 0)
		if selected == "cheap-good" {
			cheapCount++
		}
	}

	if cheapCount < 60 {
		t.Errorf("expected cheap-good to be selected more often, got %d/100", cheapCount)
	}
}

func TestAdaptiveRouter_BudgetFilter(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)

	adaptive := NewAdaptiveRouter(router, logger, DefaultAdaptiveConfig())

	adaptive.RegisterModel("expensive")
	adaptive.RegisterModel("cheap")

	for i := 0; i < 20; i++ {
		adaptive.RecordOutcome("expensive", 1.00, 100, 0.9, true)
		adaptive.RecordOutcome("cheap", 0.01, 100, 0.9, true)
	}

	// With low budget, should prefer cheap
	selected, err := adaptive.SelectModel(context.Background(), []string{"expensive", "cheap"}, 0.05, 0.05)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if selected != "cheap" {
		t.Errorf("expected cheap model with budget constraint, got %s", selected)
	}
}

func TestAdaptiveRouter_NoCandidates(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	adaptive := NewAdaptiveRouter(router, logger, DefaultAdaptiveConfig())

	_, err := adaptive.SelectModel(context.Background(), nil, 0, 0)
	if err == nil {
		t.Fatal("expected error for empty candidates")
	}
}

func TestAdaptiveRouter_GetArmStats(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	predictor := NewCostPredictor(logger)
	router := NewRouter(predictor, logger)
	adaptive := NewAdaptiveRouter(router, logger, DefaultAdaptiveConfig())

	adaptive.RegisterModel("model-a")
	adaptive.RecordOutcome("model-a", 0.01, 200, 0.9, true)

	stats := adaptive.GetArmStats()
	if len(stats) != 1 {
		t.Fatalf("expected 1 arm, got %d", len(stats))
	}
	arm := stats["model-a"]
	if arm.TotalRequests != 1 {
		t.Errorf("expected 1 request, got %d", arm.TotalRequests)
	}
}
