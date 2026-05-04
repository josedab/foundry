package federation

import (
	"log/slog"
	"testing"
)

func TestScoreRegions_ComplianceStrategy(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	policy := &PlacementPolicy{OptimizeFor: "compliance"}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// us-east-1 has ["sox", "hipaa"] (2 tags), eu-west-1 has ["gdpr", "sox"] (2 tags)
	// Both should score 2/5 = 0.4, so either is acceptable
	if decision.RegionID == "offline-1" {
		t.Error("should not place on offline region")
	}
	if decision.Score < 0 || decision.Score > 1 {
		t.Errorf("score out of range: %f", decision.Score)
	}
}

func TestScoreRegions_BalancedStrategy(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	policy := &PlacementPolicy{OptimizeFor: "balanced"}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID == "offline-1" {
		t.Error("should not place on offline region")
	}
	if decision.Score < 0 || decision.Score > 1 {
		t.Errorf("score out of range: %f", decision.Score)
	}
}

func TestScoreRegions_DefaultStrategy(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	// Empty OptimizeFor defaults to balanced
	policy := &PlacementPolicy{}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID == "" {
		t.Error("expected non-empty region")
	}
}

func TestScoreRegions_PreferredBoost(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Name: "R1", CostPerHour: 5.0, LatencyMs: 100, Status: "active", Capacity: 0.3},
			{ID: "r2", Name: "R2", CostPerHour: 5.0, LatencyMs: 100, Status: "active", Capacity: 0.3},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	policy := &PlacementPolicy{
		OptimizeFor:      "latency",
		PreferredRegions: []string{"r2"},
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// r2 gets +0.2 boost, should win
	if decision.RegionID != "r2" {
		t.Errorf("expected preferred r2, got %s", decision.RegionID)
	}
}

func TestScoreRegions_DegradedPenalty(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Name: "R1", CostPerHour: 3.0, LatencyMs: 50, Status: "active", Capacity: 0.3},
			{ID: "r2", Name: "R2", CostPerHour: 3.0, LatencyMs: 50, Status: "degraded", Capacity: 0.3},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	policy := &PlacementPolicy{OptimizeFor: "latency"}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// r2 is degraded (0.5x penalty), r1 should win
	if decision.RegionID != "r1" {
		t.Errorf("expected r1 (non-degraded), got %s", decision.RegionID)
	}
}

func TestScoreRegions_HighCapacityPenalty(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Name: "R1", CostPerHour: 3.0, LatencyMs: 50, Status: "active", Capacity: 0.3},
			{ID: "r2", Name: "R2", CostPerHour: 3.0, LatencyMs: 50, Status: "active", Capacity: 0.95},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	policy := &PlacementPolicy{OptimizeFor: "latency"}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// r2 has high capacity (0.7x penalty), r1 should win
	if decision.RegionID != "r1" {
		t.Errorf("expected r1 (lower utilization), got %s", decision.RegionID)
	}
}

func TestScoreRegions_ScoreClamping(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Name: "R1", CostPerHour: 0.01, LatencyMs: 1, Status: "active", Capacity: 0.0},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	policy := &PlacementPolicy{
		OptimizeFor:      "latency",
		PreferredRegions: []string{"r1"}, // +0.2 boost could push > 1.0
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Score > 1.0 {
		t.Errorf("score should be clamped to 1.0, got %f", decision.Score)
	}
}

func TestInterRegionLatency_SymmetricLookup(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())

	// Direct lookup
	lat := pe.InterRegionLatency("us-east-1", "eu-west-1")
	if lat != 80 {
		t.Errorf("expected 80, got %f", lat)
	}

	// Reverse lookup
	revLat := pe.InterRegionLatency("eu-west-1", "us-east-1")
	if revLat != 80 {
		t.Errorf("reverse expected 80, got %f", revLat)
	}
}

func TestInterRegionLatency_UnknownPairEstimation(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", LatencyMs: 30, Status: "active"},
			{ID: "r2", LatencyMs: 70, Status: "active"},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())

	// No latency table, should estimate as sum of region latencies
	lat := pe.InterRegionLatency("r1", "r2")
	if lat != 100 { // 30 + 70
		t.Errorf("expected 100, got %f", lat)
	}
}

func TestInterRegionLatency_BothUnknown(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	lat := pe.InterRegionLatency("unknown-a", "unknown-b")
	if lat != 0 {
		t.Errorf("expected 0 for unknown regions, got %f", lat)
	}
}

func TestEmptyCandidates(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Status: "offline"},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	_, err := pe.Place("step-1", &PlacementPolicy{OptimizeFor: "latency"})
	if err == nil {
		t.Error("expected error with all offline regions")
	}
}

func TestAllDegradedRegions(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "r1", Name: "R1", CostPerHour: 3.0, LatencyMs: 50, Status: "degraded", Capacity: 0.3},
			{ID: "r2", Name: "R2", CostPerHour: 3.0, LatencyMs: 50, Status: "degraded", Capacity: 0.3},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	decision, err := pe.Place("step-1", &PlacementPolicy{OptimizeFor: "latency"})
	if err != nil {
		t.Fatal(err)
	}
	// Should still place even though all regions are degraded
	if decision.RegionID == "" {
		t.Error("should still place on degraded regions")
	}
}

func TestResultSorting(t *testing.T) {
	topo := &Topology{
		Regions: []Region{
			{ID: "slow", Name: "Slow", LatencyMs: 400, CostPerHour: 3.0, Status: "active", Capacity: 0.3},
			{ID: "fast", Name: "Fast", LatencyMs: 10, CostPerHour: 3.0, Status: "active", Capacity: 0.3},
			{ID: "mid", Name: "Mid", LatencyMs: 200, CostPerHour: 3.0, Status: "active", Capacity: 0.3},
		},
	}
	pe := NewPlacementEngine(topo, slog.Default())
	decision, err := pe.Place("step-1", &PlacementPolicy{OptimizeFor: "latency"})
	if err != nil {
		t.Fatal(err)
	}
	if decision.RegionID != "fast" {
		t.Errorf("expected fast region first, got %s", decision.RegionID)
	}
}

func TestOverrideRegionNotFound(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	policy := &PlacementPolicy{
		StepOverrides: map[string]string{"step-1": "nonexistent-region"},
	}
	_, err := pe.Place("step-1", policy)
	if err == nil {
		t.Error("expected error for nonexistent override region")
	}
}

func TestMaxLatencyFilter(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	policy := &PlacementPolicy{
		OptimizeFor:  "latency",
		MaxLatencyMs: 50,
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// Only us-east-1 (20ms) should qualify
	if decision.RegionID != "us-east-1" {
		t.Errorf("expected us-east-1, got %s", decision.RegionID)
	}
}

func TestMaxCostFilter(t *testing.T) {
	pe := NewPlacementEngine(testTopology(), slog.Default())
	policy := &PlacementPolicy{
		OptimizeFor:    "latency",
		MaxCostPerHour: 2.5,
	}

	decision, err := pe.Place("step-1", policy)
	if err != nil {
		t.Fatal(err)
	}
	// Only ap-east-1 ($2.0) should qualify
	if decision.RegionID != "ap-east-1" {
		t.Errorf("expected ap-east-1, got %s", decision.RegionID)
	}
}
