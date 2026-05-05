package federation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"
)

// RegionRegistry manages available regions and their endpoints.
type RegionRegistry struct {
	mu       sync.RWMutex
	regions  map[string]*RegisteredRegion
	logger   *slog.Logger
}

// RegisteredRegion is a region registered for federation.
type RegisteredRegion struct {
	Region
	Endpoint     string            `json:"endpoint"`
	APIKey       string            `json:"-"`
	Healthy      bool              `json:"healthy"`
	ErrorCount   int               `json:"error_count"`
	SuccessCount int               `json:"success_count"`
	LastCheck    time.Time         `json:"last_check"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// NewRegionRegistry creates a new region registry.
func NewRegionRegistry(logger *slog.Logger) *RegionRegistry {
	return &RegionRegistry{
		regions: make(map[string]*RegisteredRegion),
		logger:  logger,
	}
}

// Register adds a region to the registry.
func (rr *RegionRegistry) Register(region Region, endpoint, apiKey string) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.regions[region.ID] = &RegisteredRegion{
		Region:   region,
		Endpoint: endpoint,
		APIKey:   apiKey,
		Healthy:  true,
	}
}

// Get returns a registered region.
func (rr *RegionRegistry) Get(id string) (*RegisteredRegion, bool) {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	r, ok := rr.regions[id]
	return r, ok
}

// ListHealthy returns all healthy regions.
func (rr *RegionRegistry) ListHealthy() []*RegisteredRegion {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	var result []*RegisteredRegion
	for _, r := range rr.regions {
		if r.Healthy {
			result = append(result, r)
		}
	}
	return result
}

// ListAll returns all regions.
func (rr *RegionRegistry) ListAll() []*RegisteredRegion {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	result := make([]*RegisteredRegion, 0, len(rr.regions))
	for _, r := range rr.regions {
		result = append(result, r)
	}
	return result
}

// MarkUnhealthy marks a region as unhealthy.
func (rr *RegionRegistry) MarkUnhealthy(id string) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	if r, ok := rr.regions[id]; ok {
		r.Healthy = false
		r.ErrorCount++
		r.LastCheck = time.Now().UTC()
		rr.logger.Warn("region marked unhealthy", slog.String("region", id))
	}
}

// MarkHealthy marks a region as healthy.
func (rr *RegionRegistry) MarkHealthy(id string) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	if r, ok := rr.regions[id]; ok {
		r.Healthy = true
		r.LastCheck = time.Now().UTC()
	}
}

// StepForwardRequest represents a request to forward a step execution to a remote region.
type StepForwardRequest struct {
	ExecutionID string                 `json:"execution_id"`
	StepID      string                 `json:"step_id"`
	Handler     string                 `json:"handler"`
	Input       json.RawMessage        `json:"input,omitempty"`
	Config      map[string]interface{} `json:"config,omitempty"`
	Timeout     time.Duration          `json:"timeout,omitempty"`
	Credentials *DelegatedCredentials  `json:"credentials,omitempty"`
}

// StepForwardResult is the result of a forwarded step execution.
type StepForwardResult struct {
	Output   json.RawMessage `json:"output,omitempty"`
	CostUSD  float64         `json:"cost_usd"`
	Error    string          `json:"error,omitempty"`
	RegionID string          `json:"region_id"`
	Duration time.Duration   `json:"duration"`
}

// DelegatedCredentials carries credentials for cross-region execution.
type DelegatedCredentials struct {
	APIKeys map[string]string `json:"api_keys,omitempty"` // provider → key
	Token   string            `json:"token,omitempty"`
	Expiry  time.Time         `json:"expiry,omitempty"`
}

// ForwardingClient sends step execution requests to remote regions.
type ForwardingClient struct {
	httpClient *http.Client
	registry   *RegionRegistry
	logger     *slog.Logger
}

// NewForwardingClient creates a new forwarding client.
func NewForwardingClient(registry *RegionRegistry, logger *slog.Logger) *ForwardingClient {
	return &ForwardingClient{
		httpClient: &http.Client{Timeout: 120 * time.Second},
		registry:   registry,
		logger:     logger,
	}
}

// ForwardStep sends a step execution to a remote region.
func (fc *ForwardingClient) ForwardStep(ctx context.Context, regionID string, req StepForwardRequest) (*StepForwardResult, error) {
	region, ok := fc.registry.Get(regionID)
	if !ok {
		return nil, fmt.Errorf("region %s not registered", regionID)
	}
	if !region.Healthy {
		return nil, fmt.Errorf("region %s is unhealthy", regionID)
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshaling forward request: %w", err)
	}

	url := fmt.Sprintf("%s/api/v1/federation/execute", region.Endpoint)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if region.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+region.APIKey)
	}

	start := time.Now()
	resp, err := fc.httpClient.Do(httpReq)
	if err != nil {
		fc.registry.MarkUnhealthy(regionID)
		return nil, fmt.Errorf("forwarding to region %s: %w", regionID, err)
	}
	defer resp.Body.Close()
	duration := time.Since(start)

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		fc.registry.MarkUnhealthy(regionID)
		return nil, fmt.Errorf("region %s returned HTTP %d: %s", regionID, resp.StatusCode, string(respBody))
	}

	var result StepForwardResult
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	result.RegionID = regionID
	result.Duration = duration

	fc.registry.MarkHealthy(regionID)
	return &result, nil
}

// ForwardWithFailover forwards a step with automatic failover to alternate regions.
func (fc *ForwardingClient) ForwardWithFailover(ctx context.Context, regionIDs []string, req StepForwardRequest) (*StepForwardResult, error) {
	var lastErr error
	for _, regionID := range regionIDs {
		result, err := fc.ForwardStep(ctx, regionID, req)
		if err == nil {
			return result, nil
		}
		lastErr = err
		fc.logger.Warn("forwarding failed, trying next region",
			slog.String("region", regionID), slog.String("error", err.Error()))
	}
	return nil, fmt.Errorf("all regions failed, last error: %w", lastErr)
}

// HealthMonitor periodically checks region health.
type HealthMonitor struct {
	registry *RegionRegistry
	client   *http.Client
	logger   *slog.Logger
}

// NewHealthMonitor creates a health monitor.
func NewHealthMonitor(registry *RegionRegistry, logger *slog.Logger) *HealthMonitor {
	return &HealthMonitor{
		registry: registry,
		client:   &http.Client{Timeout: 5 * time.Second},
		logger:   logger,
	}
}

// CheckAll pings all regions and updates their health status.
func (hm *HealthMonitor) CheckAll(ctx context.Context) map[string]bool {
	results := make(map[string]bool)
	regions := hm.registry.ListAll()

	for _, region := range regions {
		url := fmt.Sprintf("%s/health", region.Endpoint)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			hm.registry.MarkUnhealthy(region.ID)
			results[region.ID] = false
			continue
		}

		resp, err := hm.client.Do(req)
		if err != nil {
			hm.registry.MarkUnhealthy(region.ID)
			results[region.ID] = false
			continue
		}
		resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			hm.registry.MarkHealthy(region.ID)
			results[region.ID] = true
		} else {
			hm.registry.MarkUnhealthy(region.ID)
			results[region.ID] = false
		}
	}
	return results
}

// StartMonitoring starts periodic health checks.
func (hm *HealthMonitor) StartMonitoring(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				hm.CheckAll(ctx)
			}
		}
	}()
}

// TrafficBalancer distributes traffic across healthy regions.
type TrafficBalancer struct {
	registry *RegionRegistry
	logger   *slog.Logger
}

// NewTrafficBalancer creates a traffic balancer.
func NewTrafficBalancer(registry *RegionRegistry, logger *slog.Logger) *TrafficBalancer {
	return &TrafficBalancer{registry: registry, logger: logger}
}

// SelectRegion picks the best region based on health, capacity, and cost.
func (tb *TrafficBalancer) SelectRegion(policy *PlacementPolicy) (string, error) {
	healthy := tb.registry.ListHealthy()
	if len(healthy) == 0 {
		return "", fmt.Errorf("no healthy regions available")
	}

	// Filter by policy
	var candidates []*RegisteredRegion
	for _, r := range healthy {
		if policy.RequireGPU && !r.HasGPU {
			continue
		}
		if len(policy.DataResidency) > 0 && !hasAllCompliance(r.Compliance, policy.DataResidency) {
			continue
		}
		candidates = append(candidates, r)
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("no regions match policy constraints")
	}

	// Score candidates
	sort.Slice(candidates, func(i, j int) bool {
		si := tb.score(candidates[i], policy)
		sj := tb.score(candidates[j], policy)
		return si > sj
	})

	return candidates[0].ID, nil
}

func (tb *TrafficBalancer) score(r *RegisteredRegion, policy *PlacementPolicy) float64 {
	score := 1.0

	// Prefer low capacity utilization
	score += (1.0 - r.Capacity) * 0.3

	// Prefer low cost
	if r.CostPerHour > 0 {
		score += (1.0 / (1.0 + r.CostPerHour)) * 0.3
	}

	// Prefer low latency
	if r.LatencyMs > 0 {
		score += (1.0 / (1.0 + r.LatencyMs/1000)) * 0.2
	}

	// Prefer low error rate
	totalOps := r.SuccessCount + r.ErrorCount
	if totalOps > 0 {
		errorRate := float64(r.ErrorCount) / float64(totalOps)
		score += (1.0 - errorRate) * 0.2
	}

	// Bonus for preferred regions
	for _, pref := range policy.PreferredRegions {
		if r.ID == pref {
			score += 0.5
			break
		}
	}

	return score
}

// DataResidencyPolicy enforces data residency constraints.
type DataResidencyPolicy struct {
	Rules []ResidencyRule `json:"rules" yaml:"rules"`
}

// ResidencyRule defines a data residency constraint.
type ResidencyRule struct {
	DataType    string   `json:"data_type" yaml:"data_type"` // pii, financial, health
	AllowedRegions []string `json:"allowed_regions" yaml:"allowed_regions"`
	DeniedRegions  []string `json:"denied_regions" yaml:"denied_regions"`
	Compliance  []string `json:"compliance" yaml:"compliance"` // required compliance tags
}

// CheckResidency verifies that a region is allowed for a data type.
func (drp *DataResidencyPolicy) CheckResidency(regionID, dataType string, regionCompliance []string) error {
	for _, rule := range drp.Rules {
		if rule.DataType != dataType {
			continue
		}
		// Check denied regions
		for _, denied := range rule.DeniedRegions {
			if denied == regionID {
				return fmt.Errorf("region %s is denied for data type %s", regionID, dataType)
			}
		}
		// Check allowed regions (if specified)
		if len(rule.AllowedRegions) > 0 {
			allowed := false
			for _, ar := range rule.AllowedRegions {
				if ar == regionID {
					allowed = true
					break
				}
			}
			if !allowed {
				return fmt.Errorf("region %s is not in allowed regions for data type %s", regionID, dataType)
			}
		}
		// Check compliance
		if len(rule.Compliance) > 0 && !hasAllCompliance(regionCompliance, rule.Compliance) {
			return fmt.Errorf("region %s lacks required compliance for data type %s", regionID, dataType)
		}
	}
	return nil
}

// CostTracker tracks federation costs per region.
type FederationCostTracker struct {
	mu    sync.Mutex
	costs map[string]float64 // regionID → total cost
}

// NewFederationCostTracker creates a new cost tracker.
func NewFederationCostTracker() *FederationCostTracker {
	return &FederationCostTracker{costs: make(map[string]float64)}
}

// Record records a cost for a region.
func (fct *FederationCostTracker) Record(regionID string, cost float64) {
	fct.mu.Lock()
	defer fct.mu.Unlock()
	fct.costs[regionID] += cost
}

// GetCosts returns costs per region.
func (fct *FederationCostTracker) GetCosts() map[string]float64 {
	fct.mu.Lock()
	defer fct.mu.Unlock()
	result := make(map[string]float64, len(fct.costs))
	for k, v := range fct.costs {
		result[k] = v
	}
	return result
}
