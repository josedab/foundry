// Package routing provides intelligent auto-model routing with cost-based
// model tier selection and routing policy enforcement.
package routing

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
)

// RoutingPolicy defines how model selection is optimized.
type RoutingPolicy string

const (
	// PolicyCostOptimized always selects the cheapest model that meets quality thresholds.
	PolicyCostOptimized RoutingPolicy = "cost_optimized"
	// PolicyQualityFirst always selects the highest-quality model within budget.
	PolicyQualityFirst RoutingPolicy = "quality_first"
	// PolicyBalanced balances cost and quality using a weighted score.
	PolicyBalanced RoutingPolicy = "balanced"
)

// ModelTier represents a model's quality/cost tier.
type ModelTier int

const (
	TierPremium ModelTier = iota
	TierStandard
	TierEconomy
	TierLocal
)

// ModelInfo describes a model available for routing.
type ModelInfo struct {
	Name         string    `json:"name" yaml:"name"`
	Provider     string    `json:"provider" yaml:"provider"`
	Tier         ModelTier `json:"tier" yaml:"tier"`
	InputPer1K   float64   `json:"input_per_1k" yaml:"input_per_1k"`
	OutputPer1K  float64   `json:"output_per_1k" yaml:"output_per_1k"`
	QualityScore float64   `json:"quality_score" yaml:"quality_score"` // 0.0–1.0
	AvgLatencyMs float64   `json:"avg_latency_ms" yaml:"avg_latency_ms"`
	MaxTokens    int       `json:"max_tokens" yaml:"max_tokens"`
}

// EstimatedCost returns estimated cost for given token counts.
func (m ModelInfo) EstimatedCost(inputTokens, outputTokens int) float64 {
	return (float64(inputTokens) / 1000.0 * m.InputPer1K) +
		(float64(outputTokens) / 1000.0 * m.OutputPer1K)
}

// RoutingConfig configures the routing behavior for a workflow or step.
type RoutingConfig struct {
	Policy           RoutingPolicy `json:"policy" yaml:"policy"`
	BudgetThresholds []float64     `json:"budget_thresholds" yaml:"budget_thresholds"` // e.g., [0.8, 0.5, 0.2]
	PreferredModels  []string      `json:"preferred_models" yaml:"preferred_models"`
	FallbackChain    []string      `json:"fallback_chain" yaml:"fallback_chain"`
	MaxCostPerStep   float64       `json:"max_cost_per_step" yaml:"max_cost_per_step"`
	QualityThreshold float64       `json:"quality_threshold" yaml:"quality_threshold"` // min acceptable quality
}

// DefaultRoutingConfig returns a balanced routing configuration.
func DefaultRoutingConfig() RoutingConfig {
	return RoutingConfig{
		Policy:           PolicyBalanced,
		BudgetThresholds: []float64{0.8, 0.5, 0.2},
		QualityThreshold: 0.5,
	}
}

// CostPredictor predicts step costs using historical data.
type CostPredictor struct {
	mu      sync.RWMutex
	history map[string][]costRecord
	logger  *slog.Logger
}

type costRecord struct {
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Timestamp    time.Time
}

// NewCostPredictor creates a new cost predictor.
func NewCostPredictor(logger *slog.Logger) *CostPredictor {
	return &CostPredictor{
		history: make(map[string][]costRecord),
		logger:  logger,
	}
}

// Record adds a cost observation for a handler+model pair.
func (p *CostPredictor) Record(handler, model string, inputTokens, outputTokens int, costUSD float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := handler + ":" + model
	p.history[key] = append(p.history[key], costRecord{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		CostUSD:      costUSD,
		Timestamp:    time.Now(),
	})
	if len(p.history[key]) > 1000 {
		p.history[key] = p.history[key][len(p.history[key])-1000:]
	}
}

// Predict estimates the cost for a handler+model with given input size.
func (p *CostPredictor) Predict(handler, model string, estimatedInputTokens int) float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	key := handler + ":" + model
	records := p.history[key]
	if len(records) == 0 {
		return 0
	}
	var weightedSum, weightSum float64
	for i, r := range records {
		weight := math.Pow(0.95, float64(len(records)-1-i))
		ratio := 1.0
		if r.InputTokens > 0 && estimatedInputTokens > 0 {
			ratio = float64(estimatedInputTokens) / float64(r.InputTokens)
		}
		weightedSum += r.CostUSD * ratio * weight
		weightSum += weight
	}
	if weightSum == 0 {
		return 0
	}
	return weightedSum / weightSum
}

// AverageCost returns the simple average cost for a handler+model.
func (p *CostPredictor) AverageCost(handler, model string) float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	key := handler + ":" + model
	records := p.history[key]
	if len(records) == 0 {
		return 0
	}
	var total float64
	for _, r := range records {
		total += r.CostUSD
	}
	return total / float64(len(records))
}

// Router selects the optimal model for a step based on routing policy and budget state.
type Router struct {
	mu        sync.RWMutex
	models    map[string]ModelInfo
	predictor *CostPredictor
	logger    *slog.Logger
}

// NewRouter creates a new model router.
func NewRouter(predictor *CostPredictor, logger *slog.Logger) *Router {
	return &Router{
		models:    make(map[string]ModelInfo),
		predictor: predictor,
		logger:    logger,
	}
}

// RegisterModel adds a model to the routing registry.
func (r *Router) RegisterModel(info ModelInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.models[info.Name] = info
}

// RegisterDefaults registers common models with their pricing.
func (r *Router) RegisterDefaults() {
	defaults := []ModelInfo{
		{Name: "gpt-4o", Provider: "openai", Tier: TierPremium, InputPer1K: 0.0025, OutputPer1K: 0.01, QualityScore: 0.95, AvgLatencyMs: 2000, MaxTokens: 128000},
		{Name: "gpt-4o-mini", Provider: "openai", Tier: TierStandard, InputPer1K: 0.00015, OutputPer1K: 0.0006, QualityScore: 0.80, AvgLatencyMs: 1000, MaxTokens: 128000},
		{Name: "gpt-3.5-turbo", Provider: "openai", Tier: TierEconomy, InputPer1K: 0.0005, OutputPer1K: 0.0015, QualityScore: 0.65, AvgLatencyMs: 800, MaxTokens: 16385},
		{Name: "claude-sonnet-4-20250514", Provider: "anthropic", Tier: TierPremium, InputPer1K: 0.003, OutputPer1K: 0.015, QualityScore: 0.95, AvgLatencyMs: 2500, MaxTokens: 200000},
		{Name: "claude-3-5-haiku-20241022", Provider: "anthropic", Tier: TierStandard, InputPer1K: 0.0008, OutputPer1K: 0.004, QualityScore: 0.78, AvgLatencyMs: 1200, MaxTokens: 200000},
		{Name: "gemini-2.0-flash", Provider: "google", Tier: TierEconomy, InputPer1K: 0.0001, OutputPer1K: 0.0004, QualityScore: 0.70, AvgLatencyMs: 600, MaxTokens: 1000000},
		{Name: "llama3", Provider: "ollama", Tier: TierLocal, InputPer1K: 0, OutputPer1K: 0, QualityScore: 0.60, AvgLatencyMs: 500, MaxTokens: 8192},
	}
	for _, m := range defaults {
		r.RegisterModel(m)
	}
}

// SelectModel chooses the best model given routing config, budget state, and handler.
func (r *Router) SelectModel(_ context.Context, cfg RoutingConfig, handler string, remainingBudget, totalBudget float64) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(cfg.PreferredModels) == 0 && len(cfg.FallbackChain) == 0 {
		return "", fmt.Errorf("no models configured for routing")
	}

	budgetRatio := 1.0
	if totalBudget > 0 {
		budgetRatio = remainingBudget / totalBudget
	}

	// Determine max allowed tier based on budget thresholds
	maxTier := TierPremium
	if len(cfg.BudgetThresholds) >= 3 {
		if budgetRatio < cfg.BudgetThresholds[2] {
			maxTier = TierLocal
		} else if budgetRatio < cfg.BudgetThresholds[1] {
			maxTier = TierEconomy
		} else if budgetRatio < cfg.BudgetThresholds[0] {
			maxTier = TierStandard
		}
	}

	candidates := make([]string, 0, len(cfg.PreferredModels)+len(cfg.FallbackChain))
	candidates = append(candidates, cfg.PreferredModels...)
	candidates = append(candidates, cfg.FallbackChain...)

	switch cfg.Policy {
	case PolicyCostOptimized:
		return r.selectCheapest(candidates, maxTier, cfg.QualityThreshold, cfg.MaxCostPerStep, handler, remainingBudget)
	case PolicyQualityFirst:
		return r.selectHighestQuality(candidates, maxTier, cfg.MaxCostPerStep, handler, remainingBudget)
	default:
		return r.selectBalanced(candidates, maxTier, cfg.QualityThreshold, cfg.MaxCostPerStep, handler, remainingBudget)
	}
}

func (r *Router) selectCheapest(candidates []string, maxTier ModelTier, minQuality, maxCost float64, handler string, budget float64) (string, error) {
	var best string
	bestCost := math.MaxFloat64
	for _, name := range candidates {
		info, ok := r.models[name]
		if !ok || info.Tier < maxTier || info.QualityScore < minQuality {
			continue
		}
		predicted := r.predictor.Predict(handler, name, 500)
		if predicted == 0 {
			predicted = info.EstimatedCost(500, 200)
		}
		if maxCost > 0 && predicted > maxCost {
			continue
		}
		if budget > 0 && predicted > budget {
			continue
		}
		if predicted < bestCost {
			bestCost = predicted
			best = name
		}
	}
	if best == "" {
		return r.fallbackToAny(candidates)
	}
	return best, nil
}

func (r *Router) selectHighestQuality(candidates []string, maxTier ModelTier, maxCost float64, handler string, budget float64) (string, error) {
	var best string
	bestQuality := -1.0
	for _, name := range candidates {
		info, ok := r.models[name]
		if !ok || info.Tier < maxTier {
			continue
		}
		predicted := r.predictor.Predict(handler, name, 500)
		if predicted == 0 {
			predicted = info.EstimatedCost(500, 200)
		}
		if maxCost > 0 && predicted > maxCost {
			continue
		}
		if budget > 0 && predicted > budget {
			continue
		}
		if info.QualityScore > bestQuality {
			bestQuality = info.QualityScore
			best = name
		}
	}
	if best == "" {
		return r.fallbackToAny(candidates)
	}
	return best, nil
}

func (r *Router) selectBalanced(candidates []string, maxTier ModelTier, minQuality, maxCost float64, handler string, budget float64) (string, error) {
	var best string
	bestScore := -1.0
	for _, name := range candidates {
		info, ok := r.models[name]
		if !ok || info.Tier < maxTier || info.QualityScore < minQuality {
			continue
		}
		predicted := r.predictor.Predict(handler, name, 500)
		if predicted == 0 {
			predicted = info.EstimatedCost(500, 200)
		}
		if maxCost > 0 && predicted > maxCost {
			continue
		}
		if budget > 0 && predicted > budget {
			continue
		}
		costNorm := predicted / 0.10
		if costNorm > 1 {
			costNorm = 1
		}
		score := info.QualityScore*0.6 + (1-costNorm)*0.4
		if score > bestScore {
			bestScore = score
			best = name
		}
	}
	if best == "" {
		return r.fallbackToAny(candidates)
	}
	return best, nil
}

func (r *Router) fallbackToAny(candidates []string) (string, error) {
	for _, name := range candidates {
		if _, ok := r.models[name]; ok {
			return name, nil
		}
	}
	return "", fmt.Errorf("no suitable model found for routing")
}

// GetModelInfo returns info for a registered model.
func (r *Router) GetModelInfo(name string) (ModelInfo, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	info, ok := r.models[name]
	return info, ok
}

// ParseRoutingPolicy converts a string to RoutingPolicy.
func ParseRoutingPolicy(s string) (RoutingPolicy, error) {
	switch RoutingPolicy(s) {
	case PolicyCostOptimized, PolicyQualityFirst, PolicyBalanced:
		return RoutingPolicy(s), nil
	case "":
		return PolicyBalanced, nil
	default:
		return "", fmt.Errorf("unknown routing policy: %s (valid: cost_optimized, quality_first, balanced)", s)
	}
}
