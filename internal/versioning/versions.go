// Package versioning provides immutable workflow versions with canary routing,
// rollback, and version-comparison analytics.
package versioning

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

// CanaryConfig defines traffic split between workflow versions.
type CanaryConfig struct {
	Versions []VersionWeight `json:"versions"`
}

// VersionWeight assigns a traffic weight to a workflow version.
type VersionWeight struct {
	WorkflowID string  `json:"workflow_id"`
	Version    string  `json:"version"`
	Weight     float64 `json:"weight"` // 0.0 to 1.0
}

// VersionMetrics tracks performance metrics for a workflow version.
type VersionMetrics struct {
	WorkflowID   string  `json:"workflow_id"`
	Version      string  `json:"version"`
	TotalRuns    int     `json:"total_runs"`
	Successes    int     `json:"successes"`
	Failures     int     `json:"failures"`
	SuccessRate  float64 `json:"success_rate"`
	AvgCostUSD   float64 `json:"avg_cost_usd"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	TotalCostUSD float64 `json:"total_cost_usd"`
}

// VersionStore manages immutable workflow versions.
type VersionStore struct {
	mu       sync.RWMutex
	versions map[string][]*model.Workflow // name → list of versions
	canaries map[string]*CanaryConfig     // workflow name → canary config
	metrics  map[string]*VersionMetrics   // workflowID → metrics
	logger   *slog.Logger
}

// NewVersionStore creates a new version store.
func NewVersionStore(logger *slog.Logger) *VersionStore {
	return &VersionStore{
		versions: make(map[string][]*model.Workflow),
		canaries: make(map[string]*CanaryConfig),
		metrics:  make(map[string]*VersionMetrics),
		logger:   logger,
	}
}

// Store adds a workflow as an immutable version.
func (vs *VersionStore) Store(wf *model.Workflow) error {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	// Check for duplicate version
	for _, existing := range vs.versions[wf.Name] {
		if existing.Version == wf.Version {
			return fmt.Errorf("version %s already exists for workflow %s", wf.Version, wf.Name)
		}
	}

	vs.versions[wf.Name] = append(vs.versions[wf.Name], wf)
	vs.metrics[wf.ID] = &VersionMetrics{
		WorkflowID: wf.ID,
		Version:    wf.Version,
	}

	vs.logger.Info("workflow version stored",
		slog.String("name", wf.Name),
		slog.String("version", wf.Version),
		slog.String("id", wf.ID))
	return nil
}

// ListVersions returns all versions of a workflow by name.
func (vs *VersionStore) ListVersions(name string) []*model.Workflow {
	vs.mu.RLock()
	defer vs.mu.RUnlock()
	result := make([]*model.Workflow, len(vs.versions[name]))
	copy(result, vs.versions[name])
	return result
}

// GetVersion returns a specific version of a workflow.
func (vs *VersionStore) GetVersion(name, version string) (*model.Workflow, error) {
	vs.mu.RLock()
	defer vs.mu.RUnlock()
	for _, wf := range vs.versions[name] {
		if wf.Version == version {
			return wf, nil
		}
	}
	return nil, fmt.Errorf("version %s not found for workflow %s", version, name)
}

// LatestVersion returns the most recently stored version.
func (vs *VersionStore) LatestVersion(name string) (*model.Workflow, error) {
	vs.mu.RLock()
	defer vs.mu.RUnlock()
	versions := vs.versions[name]
	if len(versions) == 0 {
		return nil, fmt.Errorf("no versions found for workflow %s", name)
	}
	return versions[len(versions)-1], nil
}

// SetCanary configures canary routing for a workflow.
func (vs *VersionStore) SetCanary(workflowName string, config *CanaryConfig) error {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	// Validate weights sum to ~1.0
	totalWeight := 0.0
	for _, vw := range config.Versions {
		if vw.Weight < 0 || vw.Weight > 1 {
			return fmt.Errorf("weight must be between 0 and 1, got %f", vw.Weight)
		}
		totalWeight += vw.Weight
	}
	if totalWeight < 0.99 || totalWeight > 1.01 {
		return fmt.Errorf("weights must sum to 1.0, got %f", totalWeight)
	}

	vs.canaries[workflowName] = config
	vs.logger.Info("canary routing configured",
		slog.String("workflow", workflowName),
		slog.Int("versions", len(config.Versions)))
	return nil
}

// RouteCanary selects a workflow version based on canary weights.
func (vs *VersionStore) RouteCanary(workflowName string) (string, error) {
	vs.mu.RLock()
	defer vs.mu.RUnlock()

	config, ok := vs.canaries[workflowName]
	if !ok || len(config.Versions) == 0 {
		// No canary — return latest version
		versions := vs.versions[workflowName]
		if len(versions) == 0 {
			return "", fmt.Errorf("no versions found for workflow %s", workflowName)
		}
		return versions[len(versions)-1].ID, nil
	}

	r := rand.Float64()
	cumulative := 0.0
	for _, vw := range config.Versions {
		cumulative += vw.Weight
		if r <= cumulative {
			return vw.WorkflowID, nil
		}
	}

	// Fallback to last version in config
	return config.Versions[len(config.Versions)-1].WorkflowID, nil
}

// GetCanary returns the canary config for a workflow, or nil if none is set.
func (vs *VersionStore) GetCanary(workflowName string) *CanaryConfig {
	vs.mu.RLock()
	defer vs.mu.RUnlock()
	return vs.canaries[workflowName]
}

// RemoveCanary removes canary routing, reverting to latest version.
func (vs *VersionStore) RemoveCanary(workflowName string) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	delete(vs.canaries, workflowName)
}

// RecordExecution records metrics for a workflow version execution.
func (vs *VersionStore) RecordExecution(workflowID string, success bool, costUSD float64, latency time.Duration) {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	m, ok := vs.metrics[workflowID]
	if !ok {
		m = &VersionMetrics{WorkflowID: workflowID}
		vs.metrics[workflowID] = m
	}

	m.TotalRuns++
	m.TotalCostUSD += costUSD
	if success {
		m.Successes++
	} else {
		m.Failures++
	}
	m.SuccessRate = float64(m.Successes) / float64(m.TotalRuns)
	m.AvgCostUSD = m.TotalCostUSD / float64(m.TotalRuns)

	// Running average for latency
	latencyMs := float64(latency.Milliseconds())
	m.AvgLatencyMs = m.AvgLatencyMs + (latencyMs-m.AvgLatencyMs)/float64(m.TotalRuns)
}

// GetMetrics returns metrics for a workflow version.
func (vs *VersionStore) GetMetrics(workflowID string) *VersionMetrics {
	vs.mu.RLock()
	defer vs.mu.RUnlock()
	if m, ok := vs.metrics[workflowID]; ok {
		result := *m
		return &result
	}
	return nil
}

// CompareVersions returns metrics for all versions of a workflow.
func (vs *VersionStore) CompareVersions(workflowName string) []*VersionMetrics {
	vs.mu.RLock()
	defer vs.mu.RUnlock()

	var result []*VersionMetrics
	for _, wf := range vs.versions[workflowName] {
		if m, ok := vs.metrics[wf.ID]; ok {
			mc := *m
			mc.Version = wf.Version
			result = append(result, &mc)
		}
	}
	return result
}

// Rollback sets the canary to 100% on a specific version.
func (vs *VersionStore) Rollback(workflowName, version string) error {
	wf, err := vs.GetVersion(workflowName, version)
	if err != nil {
		return err
	}
	return vs.SetCanary(workflowName, &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: wf.ID, Version: version, Weight: 1.0},
		},
	})
}
