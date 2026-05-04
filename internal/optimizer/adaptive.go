package optimizer

import (
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
)

// RoutingStrategy controls how the adaptive optimizer selects models.
type RoutingStrategy string

const (
	StrategyCostOptimized RoutingStrategy = "cost_optimized"
	StrategyQualityFirst  RoutingStrategy = "quality_first"
	StrategyBalanced      RoutingStrategy = "balanced"
	StrategyBudgetAware   RoutingStrategy = "budget_aware"
)

// RoutingPolicy defines the strategy used for adaptive model routing.
type RoutingPolicy struct {
	Strategy       RoutingStrategy `json:"strategy"`
	QualityFloor   float64         `json:"quality_floor"`   // minimum acceptable quality (0.0-1.0)
	BudgetLimitUSD float64         `json:"budget_limit_usd"` // max budget for budget_aware strategy
}

// ModelProfile tracks a model's cost, quality, and latency statistics over time.
type ModelProfile struct {
	ModelName    string  `json:"model_name"`
	Observations int     `json:"observations"`
	TotalCost    float64 `json:"total_cost_usd"`
	AvgCost      float64 `json:"avg_cost_usd"`
	AvgQuality   float64 `json:"avg_quality"`    // 0.0-1.0
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	MinQuality   float64 `json:"min_quality"`
	MaxCost      float64 `json:"max_cost_usd"`
}

// QualityGuardrail ensures output quality doesn't drop below a threshold
// when switching models.
type QualityGuardrail struct {
	MinQuality      float64 `json:"min_quality"`       // 0.0-1.0
	WindowSize      int     `json:"window_size"`       // number of recent observations
	FailureThreshold int    `json:"failure_threshold"` // failures before reverting
}

// RoutingDecision records which model was selected and why.
type RoutingDecision struct {
	ID            string          `json:"id"`
	StepID        string          `json:"step_id"`
	OriginalModel string          `json:"original_model"`
	SelectedModel string          `json:"selected_model"`
	Strategy      RoutingStrategy `json:"strategy"`
	Reason        string          `json:"reason"`
	EstimatedSave float64         `json:"estimated_save_usd"`
	DecidedAt     time.Time       `json:"decided_at"`
}

// LearningRecord stores a single execution observation used by CostLearner.
type LearningRecord struct {
	StepID       string    `json:"step_id"`
	ModelUsed    string    `json:"model_used"`
	CostUSD      float64   `json:"cost_usd"`
	QualityScore float64   `json:"quality_score"` // 0.0-1.0
	LatencyMs    float64   `json:"latency_ms"`
	RecordedAt   time.Time `json:"recorded_at"`
}

// RouterConfig configures the AutoRouter.
type RouterConfig struct {
	QualityThreshold float64  `json:"quality_threshold"` // 0.0-1.0
	MaxCostUSD       float64  `json:"max_cost_usd"`
	PreferredModels  []string `json:"preferred_models,omitempty"`
	FallbackChain    []string `json:"fallback_chain,omitempty"`
}

// SavingsEntry records the cost difference for a single step.
type SavingsEntry struct {
	StepID        string  `json:"step_id"`
	OriginalModel string  `json:"original_model"`
	OptimizedModel string `json:"optimized_model"`
	OriginalCost  float64 `json:"original_cost_usd"`
	OptimizedCost float64 `json:"optimized_cost_usd"`
	SavedUSD      float64 `json:"saved_usd"`
}

// SavingsReport calculates how much has been saved by adaptive routing.
type SavingsReport struct {
	TotalOriginalCost  float64        `json:"total_original_cost_usd"`
	TotalOptimizedCost float64        `json:"total_optimized_cost_usd"`
	TotalSavedUSD      float64        `json:"total_saved_usd"`
	SavingsPercent     float64        `json:"savings_percent"`
	Entries            []SavingsEntry `json:"entries"`
	GeneratedAt        time.Time      `json:"generated_at"`
}

// ---------------------------------------------------------------------------
// CostLearner – simple online learner tracking cost/quality per step+model
// ---------------------------------------------------------------------------

// CostLearner tracks cost/quality correlation per step and model.
type CostLearner struct {
	mu       sync.RWMutex
	profiles map[string]map[string]*ModelProfile // stepID -> modelName -> profile
	records  []LearningRecord
	logger   *slog.Logger
}

// NewCostLearner creates a CostLearner.
func NewCostLearner(logger *slog.Logger) *CostLearner {
	return &CostLearner{
		profiles: make(map[string]map[string]*ModelProfile),
		logger:   logger,
	}
}

// Record adds an execution observation.
func (cl *CostLearner) Record(rec LearningRecord) {
	cl.mu.Lock()
	defer cl.mu.Unlock()

	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now().UTC()
	}
	cl.records = append(cl.records, rec)

	models, ok := cl.profiles[rec.StepID]
	if !ok {
		models = make(map[string]*ModelProfile)
		cl.profiles[rec.StepID] = models
	}

	p, ok := models[rec.ModelUsed]
	if !ok {
		p = &ModelProfile{
			ModelName:  rec.ModelUsed,
			MinQuality: math.MaxFloat64,
		}
		models[rec.ModelUsed] = p
	}

	p.Observations++
	p.TotalCost += rec.CostUSD
	p.AvgCost = p.TotalCost / float64(p.Observations)
	// Incremental mean for quality and latency.
	p.AvgQuality += (rec.QualityScore - p.AvgQuality) / float64(p.Observations)
	p.AvgLatencyMs += (rec.LatencyMs - p.AvgLatencyMs) / float64(p.Observations)
	if rec.QualityScore < p.MinQuality {
		p.MinQuality = rec.QualityScore
	}
	if rec.CostUSD > p.MaxCost {
		p.MaxCost = rec.CostUSD
	}
}

// Profile returns the profile for a step/model pair. Returns nil if no data.
func (cl *CostLearner) Profile(stepID, modelName string) *ModelProfile {
	cl.mu.RLock()
	defer cl.mu.RUnlock()
	if models, ok := cl.profiles[stepID]; ok {
		if p, ok := models[modelName]; ok {
			cp := *p
			return &cp
		}
	}
	return nil
}

// ProfilesForStep returns all model profiles for a given step.
func (cl *CostLearner) ProfilesForStep(stepID string) []ModelProfile {
	cl.mu.RLock()
	defer cl.mu.RUnlock()
	models, ok := cl.profiles[stepID]
	if !ok {
		return nil
	}
	out := make([]ModelProfile, 0, len(models))
	for _, p := range models {
		out = append(out, *p)
	}
	return out
}

// Records returns a copy of all learning records.
func (cl *CostLearner) Records() []LearningRecord {
	cl.mu.RLock()
	defer cl.mu.RUnlock()
	out := make([]LearningRecord, len(cl.records))
	copy(out, cl.records)
	return out
}

// ---------------------------------------------------------------------------
// AutoRouter – routes inference steps to the best model based on learned data
// ---------------------------------------------------------------------------

// AutoRouter automatically routes inference steps to the best model based on
// learned cost/quality data.
type AutoRouter struct {
	mu       sync.RWMutex
	config   RouterConfig
	learner  *CostLearner
	logger   *slog.Logger
	history  []RoutingDecision
}

// NewAutoRouter creates an AutoRouter backed by the given CostLearner.
func NewAutoRouter(cfg RouterConfig, learner *CostLearner, logger *slog.Logger) *AutoRouter {
	return &AutoRouter{
		config:  cfg,
		learner: learner,
		logger:  logger,
	}
}

// Route selects the best model for a step given the routing strategy.
// originalModel is the model currently configured for the step.
func (ar *AutoRouter) Route(stepID, originalModel string, strategy RoutingStrategy) RoutingDecision {
	ar.mu.Lock()
	defer ar.mu.Unlock()

	decision := RoutingDecision{
		ID:            uuid.New().String(),
		StepID:        stepID,
		OriginalModel: originalModel,
		SelectedModel: originalModel,
		Strategy:      strategy,
		Reason:        "no alternative found",
		DecidedAt:     time.Now().UTC(),
	}

	profiles := ar.learner.ProfilesForStep(stepID)
	if len(profiles) == 0 {
		decision.Reason = "no learned data available"
		ar.history = append(ar.history, decision)
		return decision
	}

	switch strategy {
	case StrategyCostOptimized:
		ar.routeCostOptimized(&decision, profiles)
	case StrategyQualityFirst:
		ar.routeQualityFirst(&decision, profiles)
	case StrategyBalanced:
		ar.routeBalanced(&decision, profiles)
	case StrategyBudgetAware:
		ar.routeBudgetAware(&decision, profiles)
	}

	ar.history = append(ar.history, decision)
	return decision
}

func (ar *AutoRouter) routeCostOptimized(d *RoutingDecision, profiles []ModelProfile) {
	var best *ModelProfile
	for i := range profiles {
		p := &profiles[i]
		if p.AvgQuality < ar.config.QualityThreshold {
			continue
		}
		if best == nil || p.AvgCost < best.AvgCost {
			best = p
		}
	}
	if best != nil && best.ModelName != d.OriginalModel {
		origProfile := ar.learner.Profile(d.StepID, d.OriginalModel)
		d.SelectedModel = best.ModelName
		d.Reason = fmt.Sprintf("cheapest model meeting quality threshold %.2f", ar.config.QualityThreshold)
		if origProfile != nil {
			d.EstimatedSave = origProfile.AvgCost - best.AvgCost
		}
	}
}

func (ar *AutoRouter) routeQualityFirst(d *RoutingDecision, profiles []ModelProfile) {
	var best *ModelProfile
	for i := range profiles {
		p := &profiles[i]
		if best == nil || p.AvgQuality > best.AvgQuality {
			best = p
		}
	}
	if best != nil && best.ModelName != d.OriginalModel {
		origProfile := ar.learner.Profile(d.StepID, d.OriginalModel)
		d.SelectedModel = best.ModelName
		d.Reason = fmt.Sprintf("highest quality model (%.2f avg quality)", best.AvgQuality)
		if origProfile != nil {
			d.EstimatedSave = origProfile.AvgCost - best.AvgCost
		}
	}
}

func (ar *AutoRouter) routeBalanced(d *RoutingDecision, profiles []ModelProfile) {
	// Score = quality / (cost + epsilon) — higher is better.
	var best *ModelProfile
	bestScore := -1.0
	for i := range profiles {
		p := &profiles[i]
		if p.AvgQuality < ar.config.QualityThreshold {
			continue
		}
		score := p.AvgQuality / (p.AvgCost + 1e-9)
		if score > bestScore {
			bestScore = score
			best = p
		}
	}
	if best != nil && best.ModelName != d.OriginalModel {
		origProfile := ar.learner.Profile(d.StepID, d.OriginalModel)
		d.SelectedModel = best.ModelName
		d.Reason = fmt.Sprintf("best quality/cost ratio (score %.2f)", bestScore)
		if origProfile != nil {
			d.EstimatedSave = origProfile.AvgCost - best.AvgCost
		}
	}
}

func (ar *AutoRouter) routeBudgetAware(d *RoutingDecision, profiles []ModelProfile) {
	var best *ModelProfile
	for i := range profiles {
		p := &profiles[i]
		if p.AvgQuality < ar.config.QualityThreshold {
			continue
		}
		if ar.config.MaxCostUSD > 0 && p.AvgCost > ar.config.MaxCostUSD {
			continue
		}
		if best == nil || p.AvgCost < best.AvgCost {
			best = p
		}
	}
	if best != nil && best.ModelName != d.OriginalModel {
		origProfile := ar.learner.Profile(d.StepID, d.OriginalModel)
		d.SelectedModel = best.ModelName
		d.Reason = fmt.Sprintf("cheapest within budget $%.4f", ar.config.MaxCostUSD)
		if origProfile != nil {
			d.EstimatedSave = origProfile.AvgCost - best.AvgCost
		}
	}
}

// Decisions returns a copy of all routing decisions made.
func (ar *AutoRouter) Decisions() []RoutingDecision {
	ar.mu.RLock()
	defer ar.mu.RUnlock()
	out := make([]RoutingDecision, len(ar.history))
	copy(out, ar.history)
	return out
}

// ---------------------------------------------------------------------------
// AdaptiveOptimizer – orchestrates learning & routing
// ---------------------------------------------------------------------------

// AdaptiveOptimizer learns from execution history to automatically route to
// cheaper models while preserving quality.
type AdaptiveOptimizer struct {
	mu        sync.RWMutex
	learner   *CostLearner
	router    *AutoRouter
	guardrail QualityGuardrail
	policy    RoutingPolicy
	logger    *slog.Logger
	savings   []SavingsEntry
}

// NewAdaptiveOptimizer creates a fully-wired AdaptiveOptimizer.
func NewAdaptiveOptimizer(policy RoutingPolicy, guardrail QualityGuardrail, routerCfg RouterConfig, logger *slog.Logger) *AdaptiveOptimizer {
	learner := NewCostLearner(logger)
	router := NewAutoRouter(routerCfg, learner, logger)
	return &AdaptiveOptimizer{
		learner:   learner,
		router:    router,
		guardrail: guardrail,
		policy:    policy,
		logger:    logger,
	}
}

// Observe records an execution result so the learner can update its profiles.
func (ao *AdaptiveOptimizer) Observe(rec LearningRecord) {
	ao.learner.Record(rec)
	ao.logger.Debug("observed execution",
		"step", rec.StepID,
		"model", rec.ModelUsed,
		"cost", rec.CostUSD,
		"quality", rec.QualityScore,
	)
}

// Recommend returns a routing decision for the given step.
func (ao *AdaptiveOptimizer) Recommend(stepID, currentModel string) (RoutingDecision, error) {
	decision := ao.router.Route(stepID, currentModel, ao.policy.Strategy)

	if decision.SelectedModel != currentModel {
		if !ao.passesGuardrail(stepID, decision.SelectedModel) {
			ao.logger.Warn("guardrail blocked model switch",
				"step", stepID,
				"blocked_model", decision.SelectedModel,
			)
			decision.SelectedModel = currentModel
			decision.Reason = "guardrail: quality below minimum threshold"
			decision.EstimatedSave = 0
		}
	}

	return decision, nil
}

// passesGuardrail checks whether a candidate model meets the quality guardrail.
func (ao *AdaptiveOptimizer) passesGuardrail(stepID, modelName string) bool {
	profile := ao.learner.Profile(stepID, modelName)
	if profile == nil {
		return false
	}
	if profile.Observations < ao.guardrail.WindowSize {
		return false
	}
	return profile.AvgQuality >= ao.guardrail.MinQuality
}

// RecordSaving records a realized cost saving.
func (ao *AdaptiveOptimizer) RecordSaving(entry SavingsEntry) {
	ao.mu.Lock()
	defer ao.mu.Unlock()
	entry.SavedUSD = entry.OriginalCost - entry.OptimizedCost
	ao.savings = append(ao.savings, entry)
}

// GenerateReport produces a SavingsReport from recorded savings.
func (ao *AdaptiveOptimizer) GenerateReport() SavingsReport {
	ao.mu.RLock()
	defer ao.mu.RUnlock()

	report := SavingsReport{
		Entries:     make([]SavingsEntry, len(ao.savings)),
		GeneratedAt: time.Now().UTC(),
	}
	copy(report.Entries, ao.savings)

	for _, e := range ao.savings {
		report.TotalOriginalCost += e.OriginalCost
		report.TotalOptimizedCost += e.OptimizedCost
		report.TotalSavedUSD += e.SavedUSD
	}
	if report.TotalOriginalCost > 0 {
		report.SavingsPercent = (report.TotalSavedUSD / report.TotalOriginalCost) * 100
	}

	return report
}

// Learner returns the underlying CostLearner.
func (ao *AdaptiveOptimizer) Learner() *CostLearner { return ao.learner }

// Router returns the underlying AutoRouter.
func (ao *AdaptiveOptimizer) Router() *AutoRouter { return ao.router }
