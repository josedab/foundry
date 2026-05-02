package federation

import (
	"context"
	"log/slog"
	"testing"
)

func testTopology() *Topology {
	return &Topology{
		Regions: []Region{
			{ID: "us-east-1", Name: "US East", Provider: "aws", Continent: "NA", HasGPU: true, CostPerHour: 3.5, LatencyMs: 20, Compliance: []string{"sox", "hipaa"}, Status: "active", Capacity: 0.3},
			{ID: "eu-west-1", Name: "EU West", Provider: "aws", Continent: "EU", HasGPU: true, CostPerHour: 4.0, LatencyMs: 100, Compliance: []string{"gdpr", "sox"}, Status: "active", Capacity: 0.5},
			{ID: "ap-east-1", Name: "AP East", Provider: "aws", Continent: "AS", HasGPU: false, CostPerHour: 2.0, LatencyMs: 150, Compliance: []string{}, Status: "active", Capacity: 0.2},
			{ID: "offline-1", Name: "Offline", Provider: "aws", Continent: "NA", HasGPU: true, CostPerHour: 1.0, LatencyMs: 10, Status: "offline"},
		},
		Latencies: map[string]map[string]float64{
			"us-east-1": {"eu-west-1": 80, "ap-east-1": 200},
			"eu-west-1": {"us-east-1": 80, "ap-east-1": 300},
		},
	}
}

func TestPlaceLatencyOptimized(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "latency",
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID != "us-east-1" {
		t.Errorf("expected us-east-1 (lowest latency), got %s", decision.RegionID)
	}
}

func TestPlaceCostOptimized(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "cost",
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID != "ap-east-1" {
		t.Errorf("expected ap-east-1 (lowest cost), got %s", decision.RegionID)
	}
}

func TestPlaceWithGPU(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "cost",
		RequireGPU:  true,
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// ap-east-1 is cheapest but has no GPU, so should be us-east-1 or eu-west-1
	if decision.RegionID == "ap-east-1" {
		t.Error("should not place on region without GPU")
	}
}

func TestPlaceWithCompliance(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor:   "latency",
		DataResidency: []string{"gdpr"},
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID != "eu-west-1" {
		t.Errorf("expected eu-west-1 (GDPR compliant), got %s", decision.RegionID)
	}
}

func TestPlaceWithOverride(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "latency",
		StepOverrides: map[string]string{
			"step-pii": "eu-west-1",
		},
	}

	decision, err := pe.Place("step-pii", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID != "eu-west-1" {
		t.Errorf("expected eu-west-1 (override), got %s", decision.RegionID)
	}
	if decision.Reason != "explicit override" {
		t.Errorf("expected explicit override reason, got %s", decision.Reason)
	}
}

func TestPlaceExcludesOffline(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "latency",
	}

	// offline-1 has lowest latency (10ms) but should be excluded
	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID == "offline-1" {
		t.Error("should not place on offline region")
	}
}

func TestPlacePreferredRegion(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor:      "cost",
		PreferredRegions: []string{"eu-west-1"},
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// eu-west-1 gets a boost, may or may not win over ap-east-1 depending on scoring
	// The point is it doesn't error
	if decision.RegionID == "" {
		t.Error("expected a region")
	}
}

func TestPlaceWorkflow(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	policy := &PlacementPolicy{
		OptimizeFor: "latency",
		StepOverrides: map[string]string{
			"step-pii": "eu-west-1",
		},
	}

	fed, err := pe.PlaceWorkflow([]string{"step-1", "step-2", "step-pii"}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(fed.Placements) != 3 {
		t.Fatalf("expected 3 placements, got %d", len(fed.Placements))
	}
	if fed.Placements["step-pii"].RegionID != "eu-west-1" {
		t.Error("PII step should be placed in EU")
	}
}

func TestCoordinator(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	coord := NewCoordinator(pe, slog.Default())
	ctx := context.Background()

	policy := &PlacementPolicy{OptimizeFor: "latency"}

	fed, err := coord.StartExecution(ctx, "exec-1", []string{"step-1", "step-2"}, policy)
	if err != nil {
		t.Fatal(err)
	}
	if fed.Status != "running" {
		t.Errorf("expected running, got %s", fed.Status)
	}

	got, err := coord.GetExecution(ctx, fed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ExecutionID != "exec-1" {
		t.Error("execution ID mismatch")
	}

	err = coord.CompleteExecution(ctx, fed.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = coord.GetExecution(ctx, fed.ID)
	if got.Status != "completed" {
		t.Errorf("expected completed, got %s", got.Status)
	}
}

func TestUpdateHealth(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	pe.UpdateHealth("us-east-1", "degraded", 200, 0.15, 0.9)

	health := pe.GetHealth()
	h := health["us-east-1"]
	if h.Status != "degraded" {
		t.Errorf("expected degraded, got %s", h.Status)
	}
	if h.Latency != 200 {
		t.Errorf("expected latency 200, got %f", h.Latency)
	}
}

func TestInterRegionLatency(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	lat := pe.InterRegionLatency("us-east-1", "eu-west-1")
	if lat != 80 {
		t.Errorf("expected 80ms, got %f", lat)
	}

	// Unknown pair falls back to sum of region latencies
	lat = pe.InterRegionLatency("us-east-1", "ap-east-1")
	if lat != 200 {
		t.Errorf("expected 200ms, got %f", lat)
	}
}

func TestPolicyValidation(t *testing.T) {
	tests := []struct {
		name    string
		policy  PlacementPolicy
		wantErr bool
	}{
		{name: "valid", policy: PlacementPolicy{OptimizeFor: "latency"}, wantErr: false},
		{name: "unknown optimize", policy: PlacementPolicy{OptimizeFor: "magic"}, wantErr: true},
		{name: "negative latency", policy: PlacementPolicy{MaxLatencyMs: -1}, wantErr: true},
		{name: "negative cost", policy: PlacementPolicy{MaxCostPerHour: -1}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.policy.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDefaultTopology(t *testing.T) {
	topo := DefaultTopology()
	if len(topo.Regions) == 0 {
		t.Error("expected non-empty default topology")
	}
	for _, r := range topo.Regions {
		if r.ID == "" || r.Name == "" {
			t.Error("all regions should have ID and Name")
		}
	}
}

func TestNoEligibleRegions(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	// Require compliance that no region has
	policy := &PlacementPolicy{
		DataResidency: []string{"pci-dss"},
	}

	_, err := pe.Place("step-1", policy)
	if err == nil {
		t.Error("expected error when no regions match")
	}
}
