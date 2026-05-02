// Package federation provides multi-region and multi-cloud workflow execution
// with data-residency-aware placement, cost optimization, and cross-region coordination.
package federation

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Region represents a compute region.
type Region struct {
	ID          string   `json:"id" yaml:"id"`
	Name        string   `json:"name" yaml:"name"`
	Provider    string   `json:"provider" yaml:"provider"` // aws, gcp, azure, on-prem
	Location    string   `json:"location" yaml:"location"` // e.g., us-east-1, eu-west-1
	Continent   string   `json:"continent" yaml:"continent"`
	HasGPU      bool     `json:"has_gpu" yaml:"has_gpu"`
	CostPerHour float64  `json:"cost_per_hour" yaml:"cost_per_hour"`
	LatencyMs   float64  `json:"latency_ms" yaml:"latency_ms"` // baseline latency from client
	Compliance  []string `json:"compliance,omitempty" yaml:"compliance,omitempty"` // gdpr, hipaa, sox
	Status      string   `json:"status"` // active, degraded, offline
	Capacity    float64  `json:"capacity"` // 0.0-1.0 utilization
}

// Topology defines the region graph with inter-region latencies.
type Topology struct {
	Regions    []Region          `json:"regions" yaml:"regions"`
	Latencies  map[string]map[string]float64 `json:"latencies,omitempty" yaml:"latencies,omitempty"` // regionA → regionB → ms
}

// PlacementPolicy defines rules for step placement.
type PlacementPolicy struct {
	PreferredRegions []string          `json:"preferred_regions,omitempty" yaml:"preferred_regions,omitempty"`
	DataResidency    []string          `json:"data_residency,omitempty" yaml:"data_residency,omitempty"` // required compliance tags
	OptimizeFor      string            `json:"optimize_for" yaml:"optimize_for"` // latency, cost, compliance
	MaxLatencyMs     float64           `json:"max_latency_ms,omitempty" yaml:"max_latency_ms,omitempty"`
	MaxCostPerHour   float64           `json:"max_cost_per_hour,omitempty" yaml:"max_cost_per_hour,omitempty"`
	RequireGPU       bool              `json:"require_gpu,omitempty" yaml:"require_gpu,omitempty"`
	StepOverrides    map[string]string `json:"step_overrides,omitempty" yaml:"step_overrides,omitempty"` // stepID → regionID
}

// PlacementDecision records where a step should execute.
type PlacementDecision struct {
	StepID   string  `json:"step_id"`
	RegionID string  `json:"region_id"`
	Reason   string  `json:"reason"`
	Score    float64 `json:"score"`
}

// FederatedExecution tracks a cross-region execution.
type FederatedExecution struct {
	ID          string                       `json:"id"`
	ExecutionID string                       `json:"execution_id"`
	Placements  map[string]*PlacementDecision `json:"placements"` // stepID → placement
	Status      string                       `json:"status"`
	StartedAt   time.Time                    `json:"started_at"`
	CompletedAt *time.Time                   `json:"completed_at,omitempty"`
}

// RegionHealth tracks the health of a region.
type RegionHealth struct {
	RegionID      string    `json:"region_id"`
	Status        string    `json:"status"`
	Latency       float64   `json:"latency_ms"`
	ErrorRate     float64   `json:"error_rate"`
	Capacity      float64   `json:"capacity"`
	LastChecked   time.Time `json:"last_checked"`
}

// PlacementEngine decides which region should execute each step.
type PlacementEngine struct {
	mu       sync.RWMutex
	topology *Topology
	health   map[string]*RegionHealth
	logger   *slog.Logger
}

// NewPlacementEngine creates a new placement engine.
func NewPlacementEngine(topology *Topology, logger *slog.Logger) *PlacementEngine {
	health := make(map[string]*RegionHealth)
	for _, r := range topology.Regions {
		health[r.ID] = &RegionHealth{
			RegionID:    r.ID,
			Status:      r.Status,
			Latency:     r.LatencyMs,
			Capacity:    r.Capacity,
			LastChecked: time.Now().UTC(),
		}
	}

	return &PlacementEngine{
		topology: topology,
		health:   health,
		logger:   logger,
	}
}

// Place determines the optimal region for a step based on policy.
func (pe *PlacementEngine) Place(stepID string, policy *PlacementPolicy) (*PlacementDecision, error) {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	// Check for explicit override
	if regionID, ok := policy.StepOverrides[stepID]; ok {
		for _, r := range pe.topology.Regions {
			if r.ID == regionID {
				return &PlacementDecision{
					StepID:   stepID,
					RegionID: regionID,
					Reason:   "explicit override",
					Score:    1.0,
				}, nil
			}
		}
		return nil, fmt.Errorf("override region %s not found", regionID)
	}

	candidates := pe.filterCandidates(policy)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no eligible regions for step %s", stepID)
	}

	scored := pe.scoreRegions(candidates, policy)
	if len(scored) == 0 {
		return nil, fmt.Errorf("no scored regions for step %s", stepID)
	}

	best := scored[0]
	return &PlacementDecision{
		StepID:   stepID,
		RegionID: best.region.ID,
		Reason:   best.reason,
		Score:    best.score,
	}, nil
}

type scoredRegion struct {
	region Region
	score  float64
	reason string
}

// filterCandidates removes ineligible regions.
func (pe *PlacementEngine) filterCandidates(policy *PlacementPolicy) []Region {
	var candidates []Region

	for _, r := range pe.topology.Regions {
		// Skip offline regions
		h := pe.health[r.ID]
		if h != nil && h.Status == "offline" {
			continue
		}
		if r.Status == "offline" {
			continue
		}

		// GPU requirement
		if policy.RequireGPU && !r.HasGPU {
			continue
		}

		// Compliance/data residency
		if len(policy.DataResidency) > 0 {
			if !hasAllCompliance(r.Compliance, policy.DataResidency) {
				continue
			}
		}

		// Max latency
		if policy.MaxLatencyMs > 0 && r.LatencyMs > policy.MaxLatencyMs {
			continue
		}

		// Max cost
		if policy.MaxCostPerHour > 0 && r.CostPerHour > policy.MaxCostPerHour {
			continue
		}

		candidates = append(candidates, r)
	}

	return candidates
}

// scoreRegions scores and ranks candidate regions.
func (pe *PlacementEngine) scoreRegions(candidates []Region, policy *PlacementPolicy) []scoredRegion {
	var scored []scoredRegion

	preferred := make(map[string]bool)
	for _, r := range policy.PreferredRegions {
		preferred[r] = true
	}

	for _, r := range candidates {
		var score float64
		var reason string

		switch policy.OptimizeFor {
		case "latency":
			// Lower latency = higher score
			maxLatency := 500.0 // normalize against 500ms
			score = 1.0 - (r.LatencyMs / maxLatency)
			if score < 0 {
				score = 0
			}
			reason = fmt.Sprintf("latency=%.0fms", r.LatencyMs)

		case "cost":
			// Lower cost = higher score
			maxCost := 10.0
			score = 1.0 - (r.CostPerHour / maxCost)
			if score < 0 {
				score = 0
			}
			reason = fmt.Sprintf("cost=$%.2f/hr", r.CostPerHour)

		case "compliance":
			// More compliance tags = higher score
			score = float64(len(r.Compliance)) / 5.0
			if score > 1 {
				score = 1
			}
			reason = fmt.Sprintf("compliance=%v", r.Compliance)

		default: // balanced
			latencyScore := 1.0 - (r.LatencyMs / 500.0)
			costScore := 1.0 - (r.CostPerHour / 10.0)
			capacityScore := 1.0 - r.Capacity
			score = (latencyScore*0.4 + costScore*0.3 + capacityScore*0.3)
			reason = fmt.Sprintf("balanced(lat=%.0f,cost=$%.2f,cap=%.0f%%)", r.LatencyMs, r.CostPerHour, r.Capacity*100)
		}

		// Boost for preferred regions
		if preferred[r.ID] {
			score += 0.2
			reason += " [preferred]"
		}

		// Penalize degraded regions
		if h, ok := pe.health[r.ID]; ok && h.Status == "degraded" {
			score *= 0.5
			reason += " [degraded]"
		}

		// Penalize high utilization
		if r.Capacity > 0.8 {
			score *= 0.7
			reason += " [high-load]"
		}

		score = math.Max(0, math.Min(1, score))
		scored = append(scored, scoredRegion{region: r, score: score, reason: reason})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	return scored
}

func hasAllCompliance(have, need []string) bool {
	haveSet := make(map[string]bool)
	for _, c := range have {
		haveSet[c] = true
	}
	for _, c := range need {
		if !haveSet[c] {
			return false
		}
	}
	return true
}

// PlaceWorkflow determines placement for all steps in a workflow.
func (pe *PlacementEngine) PlaceWorkflow(stepIDs []string, policy *PlacementPolicy) (*FederatedExecution, error) {
	fed := &FederatedExecution{
		ID:         uuid.New().String(),
		Placements: make(map[string]*PlacementDecision),
		Status:     "planned",
		StartedAt:  time.Now().UTC(),
	}

	for _, stepID := range stepIDs {
		decision, err := pe.Place(stepID, policy)
		if err != nil {
			return nil, fmt.Errorf("placing step %s: %w", stepID, err)
		}
		fed.Placements[stepID] = decision
		pe.logger.Info("step placed",
			slog.String("step_id", stepID),
			slog.String("region", decision.RegionID),
			slog.String("reason", decision.Reason))
	}

	return fed, nil
}

// UpdateHealth updates the health status of a region.
func (pe *PlacementEngine) UpdateHealth(regionID, status string, latency float64, errorRate, capacity float64) {
	pe.mu.Lock()
	defer pe.mu.Unlock()

	pe.health[regionID] = &RegionHealth{
		RegionID:    regionID,
		Status:      status,
		Latency:     latency,
		ErrorRate:   errorRate,
		Capacity:    capacity,
		LastChecked: time.Now().UTC(),
	}

	// Update region status
	for i, r := range pe.topology.Regions {
		if r.ID == regionID {
			pe.topology.Regions[i].Status = status
			pe.topology.Regions[i].LatencyMs = latency
			pe.topology.Regions[i].Capacity = capacity
			break
		}
	}
}

// GetHealth returns the current health of all regions.
func (pe *PlacementEngine) GetHealth() map[string]*RegionHealth {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	result := make(map[string]*RegionHealth)
	for k, v := range pe.health {
		h := *v
		result[k] = &h
	}
	return result
}

// InterRegionLatency returns the latency between two regions.
func (pe *PlacementEngine) InterRegionLatency(from, to string) float64 {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	if pe.topology.Latencies != nil {
		if fromMap, ok := pe.topology.Latencies[from]; ok {
			if lat, ok := fromMap[to]; ok {
				return lat
			}
		}
	}
	// Default estimate based on region latencies
	var fromLat, toLat float64
	for _, r := range pe.topology.Regions {
		if r.ID == from {
			fromLat = r.LatencyMs
		}
		if r.ID == to {
			toLat = r.LatencyMs
		}
	}
	return fromLat + toLat
}

// Coordinator manages cross-region step execution.
type Coordinator struct {
	mu       sync.RWMutex
	engine   *PlacementEngine
	executions map[string]*FederatedExecution
	logger   *slog.Logger
}

// NewCoordinator creates a new cross-region coordinator.
func NewCoordinator(engine *PlacementEngine, logger *slog.Logger) *Coordinator {
	return &Coordinator{
		engine:     engine,
		executions: make(map[string]*FederatedExecution),
		logger:     logger,
	}
}

// StartExecution creates a federated execution plan.
func (c *Coordinator) StartExecution(_ context.Context, executionID string, stepIDs []string, policy *PlacementPolicy) (*FederatedExecution, error) {
	fed, err := c.engine.PlaceWorkflow(stepIDs, policy)
	if err != nil {
		return nil, err
	}

	fed.ExecutionID = executionID
	fed.Status = "running"

	c.mu.Lock()
	c.executions[fed.ID] = fed
	c.mu.Unlock()

	c.logger.Info("federated execution started",
		slog.String("fed_id", fed.ID),
		slog.String("execution_id", executionID),
		slog.Int("steps", len(stepIDs)))

	return fed, nil
}

// GetExecution retrieves a federated execution by ID.
func (c *Coordinator) GetExecution(_ context.Context, id string) (*FederatedExecution, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	fed, ok := c.executions[id]
	if !ok {
		return nil, fmt.Errorf("federated execution %s not found", id)
	}
	return fed, nil
}

// CompleteExecution marks a federated execution as complete.
func (c *Coordinator) CompleteExecution(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	fed, ok := c.executions[id]
	if !ok {
		return fmt.Errorf("federated execution %s not found", id)
	}
	now := time.Now().UTC()
	fed.CompletedAt = &now
	fed.Status = "completed"
	return nil
}

// Validate checks a placement policy for correctness.
func (p *PlacementPolicy) Validate() error {
	switch p.OptimizeFor {
	case "", "latency", "cost", "compliance", "balanced":
	default:
		return fmt.Errorf("unknown optimization target: %s", p.OptimizeFor)
	}
	if p.MaxLatencyMs < 0 {
		return fmt.Errorf("max_latency_ms must be non-negative")
	}
	if p.MaxCostPerHour < 0 {
		return fmt.Errorf("max_cost_per_hour must be non-negative")
	}
	return nil
}

// DefaultTopology returns a sample multi-region topology.
func DefaultTopology() *Topology {
	return &Topology{
		Regions: []Region{
			{ID: "us-east-1", Name: "US East (Virginia)", Provider: "aws", Location: "us-east-1", Continent: "NA", HasGPU: true, CostPerHour: 3.5, LatencyMs: 20, Compliance: []string{"sox", "hipaa"}, Status: "active"},
			{ID: "us-west-2", Name: "US West (Oregon)", Provider: "aws", Location: "us-west-2", Continent: "NA", HasGPU: true, CostPerHour: 3.0, LatencyMs: 50, Compliance: []string{"sox"}, Status: "active"},
			{ID: "eu-west-1", Name: "EU (Ireland)", Provider: "aws", Location: "eu-west-1", Continent: "EU", HasGPU: true, CostPerHour: 4.0, LatencyMs: 100, Compliance: []string{"gdpr", "sox"}, Status: "active"},
			{ID: "eu-central-1", Name: "EU (Frankfurt)", Provider: "aws", Location: "eu-central-1", Continent: "EU", HasGPU: false, CostPerHour: 3.8, LatencyMs: 110, Compliance: []string{"gdpr"}, Status: "active"},
			{ID: "ap-northeast-1", Name: "Asia Pacific (Tokyo)", Provider: "aws", Location: "ap-northeast-1", Continent: "AS", HasGPU: true, CostPerHour: 4.5, LatencyMs: 150, Compliance: []string{}, Status: "active"},
			{ID: "gcp-us-central1", Name: "GCP US Central", Provider: "gcp", Location: "us-central1", Continent: "NA", HasGPU: true, CostPerHour: 2.8, LatencyMs: 30, Compliance: []string{"sox"}, Status: "active"},
		},
		Latencies: map[string]map[string]float64{
			"us-east-1":      {"us-west-2": 60, "eu-west-1": 80, "ap-northeast-1": 180},
			"us-west-2":      {"us-east-1": 60, "eu-west-1": 140, "ap-northeast-1": 120},
			"eu-west-1":      {"us-east-1": 80, "eu-central-1": 10, "ap-northeast-1": 250},
			"eu-central-1":   {"eu-west-1": 10, "us-east-1": 90},
			"ap-northeast-1": {"us-east-1": 180, "us-west-2": 120, "eu-west-1": 250},
		},
	}
}
