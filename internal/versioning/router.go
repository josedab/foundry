// Package versioning provides immutable workflow versions with canary routing,
// traffic splitting, rollback, and per-version analytics.
//
// This file extends the base VersionStore with a CanaryRouter for HTTP/API-level
// traffic splitting and a VersionDashboard for aggregated per-version metrics.
package versioning

import (
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// CanaryRouter provides traffic-splitting between workflow versions.
type CanaryRouter struct {
	store  *VersionStore
	logger *slog.Logger
}

// NewCanaryRouter creates a router backed by a version store.
func NewCanaryRouter(store *VersionStore, logger *slog.Logger) *CanaryRouter {
	return &CanaryRouter{store: store, logger: logger}
}

// Route returns the workflow ID to use for a given workflow name,
// respecting canary weights if configured.
func (cr *CanaryRouter) Route(workflowName string) (string, error) {
	return cr.store.RouteCanary(workflowName)
}

// SetTrafficSplit configures traffic distribution between versions.
func (cr *CanaryRouter) SetTrafficSplit(workflowName string, splits map[string]float64) error {
	var weights []VersionWeight
	for version, weight := range splits {
		wf, err := cr.store.GetVersion(workflowName, version)
		if err != nil {
			return fmt.Errorf("version %s: %w", version, err)
		}
		weights = append(weights, VersionWeight{
			WorkflowID: wf.ID,
			Version:    version,
			Weight:     weight,
		})
	}
	return cr.store.SetCanary(workflowName, &CanaryConfig{Versions: weights})
}

// PromoteVersion sets 100% traffic to a specific version.
func (cr *CanaryRouter) PromoteVersion(workflowName, version string) error {
	return cr.store.Rollback(workflowName, version)
}

// VersionDashboard provides aggregated per-version analytics.
type VersionDashboard struct {
	mu          sync.RWMutex
	snapshots   map[string][]MetricSnapshot // workflowID → time-series
	maxHistory  int
}

// MetricSnapshot captures metrics at a point in time.
type MetricSnapshot struct {
	Timestamp    time.Time `json:"timestamp"`
	TotalRuns    int       `json:"total_runs"`
	SuccessRate  float64   `json:"success_rate"`
	AvgCostUSD   float64   `json:"avg_cost_usd"`
	AvgLatencyMs float64   `json:"avg_latency_ms"`
	ErrorRate    float64   `json:"error_rate"`
}

// VersionComparison holds side-by-side metrics for two versions.
type VersionComparison struct {
	WorkflowName string           `json:"workflow_name"`
	Versions     []VersionSummary `json:"versions"`
}

// VersionSummary summarizes a single version's performance.
type VersionSummary struct {
	Version      string  `json:"version"`
	WorkflowID   string  `json:"workflow_id"`
	TotalRuns    int     `json:"total_runs"`
	SuccessRate  float64 `json:"success_rate"`
	AvgCostUSD   float64 `json:"avg_cost_usd"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	IsCanary     bool    `json:"is_canary"`
	TrafficPct   float64 `json:"traffic_pct"`
}

// NewVersionDashboard creates a new dashboard with configurable history depth.
func NewVersionDashboard(maxHistory int) *VersionDashboard {
	if maxHistory <= 0 {
		maxHistory = 1000
	}
	return &VersionDashboard{
		snapshots:  make(map[string][]MetricSnapshot),
		maxHistory: maxHistory,
	}
}

// RecordSnapshot captures a point-in-time snapshot of version metrics.
func (d *VersionDashboard) RecordSnapshot(workflowID string, metrics *VersionMetrics) {
	if metrics == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	errorRate := 0.0
	if metrics.TotalRuns > 0 {
		errorRate = float64(metrics.Failures) / float64(metrics.TotalRuns)
	}

	snap := MetricSnapshot{
		Timestamp:    time.Now().UTC(),
		TotalRuns:    metrics.TotalRuns,
		SuccessRate:  metrics.SuccessRate,
		AvgCostUSD:   metrics.AvgCostUSD,
		AvgLatencyMs: metrics.AvgLatencyMs,
		ErrorRate:    errorRate,
	}

	snaps := d.snapshots[workflowID]
	if len(snaps) >= d.maxHistory {
		snaps = snaps[1:]
	}
	d.snapshots[workflowID] = append(snaps, snap)
}

// GetHistory returns the metric history for a workflow version.
func (d *VersionDashboard) GetHistory(workflowID string) []MetricSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()
	snaps := d.snapshots[workflowID]
	result := make([]MetricSnapshot, len(snaps))
	copy(result, snaps)
	return result
}

// CompareVersions builds a side-by-side comparison for all versions of a workflow.
func (d *VersionDashboard) CompareVersions(store *VersionStore, workflowName string) *VersionComparison {
	versions := store.ListVersions(workflowName)
	metrics := store.CompareVersions(workflowName)

	metricsMap := make(map[string]*VersionMetrics)
	for _, m := range metrics {
		metricsMap[m.Version] = m
	}

	store.mu.RLock()
	canary := store.canaries[workflowName]
	store.mu.RUnlock()

	canaryWeights := make(map[string]float64)
	if canary != nil {
		for _, vw := range canary.Versions {
			canaryWeights[vw.Version] = vw.Weight * 100
		}
	}

	comp := &VersionComparison{
		WorkflowName: workflowName,
	}

	for _, wf := range versions {
		summary := VersionSummary{
			Version:    wf.Version,
			WorkflowID: wf.ID,
		}
		if m, ok := metricsMap[wf.Version]; ok {
			summary.TotalRuns = m.TotalRuns
			summary.SuccessRate = m.SuccessRate
			summary.AvgCostUSD = m.AvgCostUSD
			summary.AvgLatencyMs = m.AvgLatencyMs
			summary.TotalCostUSD = m.TotalCostUSD
		}
		if pct, ok := canaryWeights[wf.Version]; ok {
			summary.IsCanary = true
			summary.TrafficPct = pct
		}
		comp.Versions = append(comp.Versions, summary)
	}

	return comp
}
