package versioning

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// RollbackReason describes why an auto-rollback was triggered.
type RollbackReason string

const (
	RollbackErrorRate   RollbackReason = "error_rate_exceeded"
	RollbackCostBreach  RollbackReason = "cost_threshold_exceeded"
	RollbackLatencyHigh RollbackReason = "latency_threshold_exceeded"
	RollbackManual      RollbackReason = "manual"
)

// CanaryPolicy defines thresholds for auto-rollback.
type CanaryPolicy struct {
	MaxErrorRate       float64       `json:"max_error_rate"`       // 0.0–1.0, e.g. 0.05 for 5%
	MaxCostPerRun      float64       `json:"max_cost_per_run"`     // USD
	MaxLatencyMs       float64       `json:"max_latency_ms"`
	MinSampleSize      int           `json:"min_sample_size"`      // min runs before evaluating
	EvaluationInterval time.Duration `json:"evaluation_interval"`
	RollbackVersion    string        `json:"rollback_version"`     // version to roll back to
}

// DefaultCanaryPolicy returns reasonable defaults for canary evaluation.
func DefaultCanaryPolicy() *CanaryPolicy {
	return &CanaryPolicy{
		MaxErrorRate:       0.10,
		MaxCostPerRun:      1.00,
		MaxLatencyMs:       30000,
		MinSampleSize:      10,
		EvaluationInterval: 30 * time.Second,
		RollbackVersion:    "",
	}
}

// RollbackEvent records an auto-rollback occurrence.
type RollbackEvent struct {
	WorkflowName   string         `json:"workflow_name"`
	FromVersion    string         `json:"from_version"`
	ToVersion      string         `json:"to_version"`
	Reason         RollbackReason `json:"reason"`
	MetricValue    float64        `json:"metric_value"`
	ThresholdValue float64        `json:"threshold_value"`
	Timestamp      time.Time      `json:"timestamp"`
}

// HealthMonitor watches canary deployments and triggers auto-rollback
// when thresholds are breached.
type HealthMonitor struct {
	mu             sync.RWMutex
	store          *VersionStore
	policies       map[string]*CanaryPolicy  // workflow name → policy
	rollbackEvents []RollbackEvent
	callbacks      []func(RollbackEvent)
	logger         *slog.Logger
}

// NewHealthMonitor creates a health monitor for canary deployments.
func NewHealthMonitor(store *VersionStore, logger *slog.Logger) *HealthMonitor {
	return &HealthMonitor{
		store:    store,
		policies: make(map[string]*CanaryPolicy),
		logger:   logger,
	}
}

// SetPolicy configures auto-rollback policy for a workflow.
func (hm *HealthMonitor) SetPolicy(workflowName string, policy *CanaryPolicy) {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	hm.policies[workflowName] = policy
}

// OnRollback registers a callback to be invoked when auto-rollback occurs.
func (hm *HealthMonitor) OnRollback(fn func(RollbackEvent)) {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	hm.callbacks = append(hm.callbacks, fn)
}

// GetRollbackHistory returns all rollback events.
func (hm *HealthMonitor) GetRollbackHistory() []RollbackEvent {
	hm.mu.RLock()
	defer hm.mu.RUnlock()
	result := make([]RollbackEvent, len(hm.rollbackEvents))
	copy(result, hm.rollbackEvents)
	return result
}

// Start begins periodic health evaluation of all canary deployments.
func (hm *HealthMonitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				hm.evaluateAll()
			}
		}
	}()
}

func (hm *HealthMonitor) evaluateAll() {
	hm.mu.RLock()
	policies := make(map[string]*CanaryPolicy, len(hm.policies))
	for k, v := range hm.policies {
		policies[k] = v
	}
	hm.mu.RUnlock()

	for workflowName, policy := range policies {
		hm.evaluateWorkflow(workflowName, policy)
	}
}

func (hm *HealthMonitor) evaluateWorkflow(workflowName string, policy *CanaryPolicy) {
	hm.store.mu.RLock()
	canary, hasCanary := hm.store.canaries[workflowName]
	hm.store.mu.RUnlock()

	if !hasCanary || len(canary.Versions) < 2 {
		return
	}

	// Find the canary version (non-primary, lower weight)
	for _, vw := range canary.Versions {
		if vw.Weight >= 1.0 {
			continue // This is the primary, skip
		}

		metrics := hm.store.GetMetrics(vw.WorkflowID)
		if metrics == nil || metrics.TotalRuns < policy.MinSampleSize {
			continue
		}

		// Check error rate
		errorRate := 1.0 - metrics.SuccessRate
		if policy.MaxErrorRate > 0 && errorRate > policy.MaxErrorRate {
			hm.triggerRollback(workflowName, vw.Version, policy, RollbackErrorRate, errorRate, policy.MaxErrorRate)
			return
		}

		// Check cost per run
		if policy.MaxCostPerRun > 0 && metrics.AvgCostUSD > policy.MaxCostPerRun {
			hm.triggerRollback(workflowName, vw.Version, policy, RollbackCostBreach, metrics.AvgCostUSD, policy.MaxCostPerRun)
			return
		}

		// Check latency
		if policy.MaxLatencyMs > 0 && metrics.AvgLatencyMs > policy.MaxLatencyMs {
			hm.triggerRollback(workflowName, vw.Version, policy, RollbackLatencyHigh, metrics.AvgLatencyMs, policy.MaxLatencyMs)
			return
		}
	}
}

func (hm *HealthMonitor) triggerRollback(workflowName, fromVersion string, policy *CanaryPolicy, reason RollbackReason, actual, threshold float64) {
	toVersion := policy.RollbackVersion
	if toVersion == "" {
		// Find the primary (highest weight) version
		hm.store.mu.RLock()
		canary := hm.store.canaries[workflowName]
		hm.store.mu.RUnlock()
		if canary != nil {
			bestWeight := 0.0
			for _, vw := range canary.Versions {
				if vw.Version != fromVersion && vw.Weight > bestWeight {
					bestWeight = vw.Weight
					toVersion = vw.Version
				}
			}
		}
	}

	if toVersion == "" {
		hm.logger.Error("auto-rollback: no target version found",
			slog.String("workflow", workflowName))
		return
	}

	event := RollbackEvent{
		WorkflowName:   workflowName,
		FromVersion:    fromVersion,
		ToVersion:      toVersion,
		Reason:         reason,
		MetricValue:    actual,
		ThresholdValue: threshold,
		Timestamp:      time.Now().UTC(),
	}

	// Execute rollback
	if err := hm.store.Rollback(workflowName, toVersion); err != nil {
		hm.logger.Error("auto-rollback failed",
			slog.String("workflow", workflowName),
			slog.String("error", err.Error()))
		return
	}

	hm.mu.Lock()
	hm.rollbackEvents = append(hm.rollbackEvents, event)
	callbacks := make([]func(RollbackEvent), len(hm.callbacks))
	copy(callbacks, hm.callbacks)
	hm.mu.Unlock()

	hm.logger.Warn("auto-rollback triggered",
		slog.String("workflow", workflowName),
		slog.String("from", fromVersion),
		slog.String("to", toVersion),
		slog.String("reason", string(reason)),
		slog.Float64("metric", actual),
		slog.Float64("threshold", threshold))

	for _, cb := range callbacks {
		cb(event)
	}
}

// GradualRollout manages incremental traffic shifting for canary deployments.
type GradualRollout struct {
	mu       sync.Mutex
	store    *VersionStore
	monitor  *HealthMonitor
	plans    map[string]*RolloutPlan // workflow name → active plan
	logger   *slog.Logger
}

// NewGradualRollout creates a gradual rollout manager.
func NewGradualRollout(store *VersionStore, monitor *HealthMonitor, logger *slog.Logger) *GradualRollout {
	return &GradualRollout{
		store:   store,
		monitor: monitor,
		plans:   make(map[string]*RolloutPlan),
		logger:  logger,
	}
}

// RolloutPlan defines the stages of a gradual rollout.
type RolloutPlan struct {
	WorkflowName  string    `json:"workflow_name"`
	NewVersion    string    `json:"new_version"`
	StableVersion string    `json:"stable_version"`
	Stages        []float64 `json:"stages"` // weight increments, e.g. [0.05, 0.10, 0.25, 0.50, 1.0]
	CurrentStage  int       `json:"current_stage"`
}

// DefaultRolloutStages returns standard canary progression stages.
func DefaultRolloutStages() []float64 {
	return []float64{0.05, 0.10, 0.25, 0.50, 1.0}
}

// StartRollout begins a gradual canary deployment.
func (gr *GradualRollout) StartRollout(workflowName, newVersion, stableVersion string, policy *CanaryPolicy) (*RolloutPlan, error) {
	plan := &RolloutPlan{
		WorkflowName:  workflowName,
		NewVersion:    newVersion,
		StableVersion: stableVersion,
		Stages:        DefaultRolloutStages(),
		CurrentStage:  0,
	}

	// Set initial canary weight
	if err := gr.applyStage(plan); err != nil {
		return nil, fmt.Errorf("applying initial stage: %w", err)
	}

	// Configure health policy
	if policy == nil {
		policy = DefaultCanaryPolicy()
	}
	policy.RollbackVersion = stableVersion
	gr.monitor.SetPolicy(workflowName, policy)

	gr.logger.Info("gradual rollout started",
		slog.String("workflow", workflowName),
		slog.String("new_version", newVersion),
		slog.Float64("initial_weight", plan.Stages[0]))

	gr.mu.Lock()
	gr.plans[workflowName] = plan
	gr.mu.Unlock()

	return plan, nil
}

// AdvanceStage moves to the next rollout stage for the given workflow.
func (gr *GradualRollout) AdvanceStage(workflowName string) (*RolloutPlan, error) {
	gr.mu.Lock()
	defer gr.mu.Unlock()

	plan, ok := gr.plans[workflowName]
	if !ok {
		return nil, fmt.Errorf("no active rollout for %s", workflowName)
	}

	if plan.CurrentStage >= len(plan.Stages)-1 {
		return nil, fmt.Errorf("already at final stage")
	}

	plan.CurrentStage++
	if err := gr.applyStage(plan); err != nil {
		plan.CurrentStage-- // revert on failure
		return nil, err
	}
	return plan, nil
}

// GetPlan returns the active rollout plan for a workflow, or nil if none exists.
func (gr *GradualRollout) GetPlan(workflowName string) *RolloutPlan {
	gr.mu.Lock()
	defer gr.mu.Unlock()
	return gr.plans[workflowName]
}

func (gr *GradualRollout) applyStage(plan *RolloutPlan) error {
	newWeight := plan.Stages[plan.CurrentStage]
	stableWeight := 1.0 - newWeight

	newWf, err := gr.store.GetVersion(plan.WorkflowName, plan.NewVersion)
	if err != nil {
		return err
	}
	stableWf, err := gr.store.GetVersion(plan.WorkflowName, plan.StableVersion)
	if err != nil {
		return err
	}

	if newWeight >= 1.0 {
		// Full promotion
		return gr.store.SetCanary(plan.WorkflowName, &CanaryConfig{
			Versions: []VersionWeight{
				{WorkflowID: newWf.ID, Version: plan.NewVersion, Weight: 1.0},
			},
		})
	}

	return gr.store.SetCanary(plan.WorkflowName, &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: stableWf.ID, Version: plan.StableVersion, Weight: stableWeight},
			{WorkflowID: newWf.ID, Version: plan.NewVersion, Weight: newWeight},
		},
	})
}
