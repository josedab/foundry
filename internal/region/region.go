// Package region provides multi-region execution with data residency routing,
// geo-aware model selection, and cross-region step delegation.
package region

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Region represents a geographic deployment region.
type Region struct {
	ID          string   `json:"id" yaml:"id"`                 // e.g. "us-east-1", "eu-west-1"
	Name        string   `json:"name" yaml:"name"`             // human-readable name
	Location    string   `json:"location" yaml:"location"`     // e.g. "Virginia, US"
	Compliance  []string `json:"compliance" yaml:"compliance"` // e.g. ["GDPR", "HIPAA"]
	Endpoint    string   `json:"endpoint" yaml:"endpoint"`     // region API endpoint
	Available   bool     `json:"available" yaml:"available"`
	LatencyMs   float64  `json:"latency_ms" yaml:"latency_ms"` // avg latency from primary
	Models      []string `json:"models" yaml:"models"`         // available models
}

// DataResidencyPolicy defines where data can be processed.
type DataResidencyPolicy struct {
	AllowedRegions []string          `json:"allowed_regions" yaml:"allowed_regions"`
	DeniedRegions  []string          `json:"denied_regions" yaml:"denied_regions"`
	RequiredCerts  []string          `json:"required_certs" yaml:"required_certs"` // e.g. ["GDPR", "HIPAA"]
	DataClass      string            `json:"data_class" yaml:"data_class"`         // public, internal, restricted, pii
	Overrides      map[string]string `json:"overrides,omitempty" yaml:"overrides,omitempty"` // step_id → region
}

// RegionConfig configures multi-region behavior for a workflow.
type RegionConfig struct {
	PrimaryRegion    string               `json:"primary_region" yaml:"primary_region"`
	ResidencyPolicy  *DataResidencyPolicy `json:"residency_policy,omitempty" yaml:"residency_policy,omitempty"`
	FallbackRegions  []string             `json:"fallback_regions,omitempty" yaml:"fallback_regions,omitempty"`
	PreferLocal      bool                 `json:"prefer_local" yaml:"prefer_local"`
}

// Router selects the appropriate region for step execution based on
// data residency requirements, model availability, and latency.
type Router struct {
	mu      sync.RWMutex
	regions map[string]*Region
	logger  *slog.Logger
}

// NewRouter creates a new region router.
func NewRouter(logger *slog.Logger) *Router {
	return &Router{
		regions: make(map[string]*Region),
		logger:  logger,
	}
}

// RegisterRegion adds a region to the routing pool.
func (r *Router) RegisterRegion(region *Region) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regions[region.ID] = region
}

// RegisterDefaults registers common cloud regions.
func (r *Router) RegisterDefaults() {
	defaults := []*Region{
		{ID: "us-east-1", Name: "US East", Location: "Virginia, US", Compliance: []string{"HIPAA", "SOC2"}, Available: true, LatencyMs: 10},
		{ID: "us-west-2", Name: "US West", Location: "Oregon, US", Compliance: []string{"HIPAA", "SOC2"}, Available: true, LatencyMs: 50},
		{ID: "eu-west-1", Name: "EU West", Location: "Ireland, EU", Compliance: []string{"GDPR", "SOC2"}, Available: true, LatencyMs: 80},
		{ID: "eu-central-1", Name: "EU Central", Location: "Frankfurt, DE", Compliance: []string{"GDPR", "SOC2"}, Available: true, LatencyMs: 90},
		{ID: "ap-northeast-1", Name: "Asia Pacific", Location: "Tokyo, JP", Compliance: []string{"SOC2"}, Available: true, LatencyMs: 120},
		{ID: "ap-southeast-1", Name: "Asia Southeast", Location: "Singapore, SG", Compliance: []string{"SOC2"}, Available: true, LatencyMs: 140},
	}
	for _, reg := range defaults {
		r.RegisterRegion(reg)
	}
}

// RouteResult contains the routing decision for a step.
type RouteResult struct {
	Region     string `json:"region"`
	Reason     string `json:"reason"`
	Delegated  bool   `json:"delegated"`   // true if step runs in a different region
	ModelHint  string `json:"model_hint,omitempty"`
}

// RouteStep determines which region should execute a given step.
func (r *Router) RouteStep(_ context.Context, stepID, modelName string, config *RegionConfig) (*RouteResult, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if config == nil {
		return &RouteResult{Region: "us-east-1", Reason: "default"}, nil
	}

	// Check for step-level override
	if config.ResidencyPolicy != nil {
		if override, ok := config.ResidencyPolicy.Overrides[stepID]; ok {
			if reg, ok := r.regions[override]; ok && reg.Available {
				return &RouteResult{
					Region:    override,
					Reason:    "step_override",
					Delegated: override != config.PrimaryRegion,
				}, nil
			}
		}
	}

	// Filter by compliance requirements
	candidates := r.filterByCompliance(config)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no regions satisfy compliance requirements: %v", config.ResidencyPolicy.RequiredCerts)
	}

	// Filter by model availability
	if modelName != "" {
		candidates = r.filterByModel(candidates, modelName)
	}

	if len(candidates) == 0 {
		// Fallback to primary if no candidates
		return &RouteResult{
			Region: config.PrimaryRegion,
			Reason: "fallback_no_model_match",
		}, nil
	}

	// Select by latency preference
	if config.PreferLocal {
		return &RouteResult{
			Region: config.PrimaryRegion,
			Reason: "prefer_local",
		}, nil
	}

	best := r.selectLowestLatency(candidates)
	return &RouteResult{
		Region:    best.ID,
		Reason:    "lowest_latency",
		Delegated: best.ID != config.PrimaryRegion,
	}, nil
}

func (r *Router) filterByCompliance(config *RegionConfig) []*Region {
	var candidates []*Region

	for _, reg := range r.regions {
		if !reg.Available {
			continue
		}

		// Check allowed/denied lists
		if config.ResidencyPolicy != nil {
			if len(config.ResidencyPolicy.AllowedRegions) > 0 && !contains(config.ResidencyPolicy.AllowedRegions, reg.ID) {
				continue
			}
			if contains(config.ResidencyPolicy.DeniedRegions, reg.ID) {
				continue
			}

			// Check compliance certifications
			if !hasAllCerts(reg.Compliance, config.ResidencyPolicy.RequiredCerts) {
				continue
			}
		}

		candidates = append(candidates, reg)
	}

	return candidates
}

func (r *Router) filterByModel(candidates []*Region, modelName string) []*Region {
	var filtered []*Region
	for _, reg := range candidates {
		if len(reg.Models) == 0 || contains(reg.Models, modelName) {
			filtered = append(filtered, reg)
		}
	}
	return filtered
}

func (r *Router) selectLowestLatency(candidates []*Region) *Region {
	var best *Region
	for _, reg := range candidates {
		if best == nil || reg.LatencyMs < best.LatencyMs {
			best = reg
		}
	}
	return best
}

// GetRegion returns info about a registered region.
func (r *Router) GetRegion(id string) (*Region, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	reg, ok := r.regions[id]
	return reg, ok
}

// ListRegions returns all registered regions.
func (r *Router) ListRegions() []*Region {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Region, 0, len(r.regions))
	for _, reg := range r.regions {
		result = append(result, reg)
	}
	return result
}

// Delegator manages cross-region step execution.
type Delegator struct {
	router *Router
	logger *slog.Logger
}

// NewDelegator creates a cross-region step delegator.
func NewDelegator(router *Router, logger *slog.Logger) *Delegator {
	return &Delegator{router: router, logger: logger}
}

// DelegateResult contains the result of a delegated step execution.
type DelegateResult struct {
	Region      string        `json:"region"`
	Output      []byte        `json:"output"`
	CostUSD     float64       `json:"cost_usd"`
	LatencyMs   float64       `json:"latency_ms"`
	DelegatedAt time.Time     `json:"delegated_at"`
}

// Delegate sends a step for execution in a remote region.
// In production, this would make an RPC to the target region's Foundry instance.
func (d *Delegator) Delegate(ctx context.Context, regionID, executionID, stepID string, input []byte) (*DelegateResult, error) {
	reg, ok := d.router.GetRegion(regionID)
	if !ok {
		return nil, fmt.Errorf("region %s not found", regionID)
	}

	if !reg.Available {
		return nil, fmt.Errorf("region %s is not available", regionID)
	}

	d.logger.Info("delegating step to remote region",
		slog.String("region", regionID),
		slog.String("execution_id", executionID),
		slog.String("step_id", stepID))

	// In production: make gRPC/HTTP call to reg.Endpoint
	// For now, return a placeholder indicating delegation was prepared
	return &DelegateResult{
		Region:      regionID,
		DelegatedAt: time.Now().UTC(),
	}, nil
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func hasAllCerts(have, need []string) bool {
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
