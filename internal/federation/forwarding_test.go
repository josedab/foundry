package federation

import (
	"log/slog"
	"testing"
)

func TestRegionRegistry(t *testing.T) {
	logger := slog.Default()
	registry := NewRegionRegistry(logger)

	registry.Register(Region{
		ID: "us-east-1", Name: "US East", Provider: "aws",
		Location: "us-east-1", Compliance: []string{"hipaa", "sox"},
		HasGPU: true, CostPerHour: 2.50,
	}, "https://us-east.foundry.ai", "key1")

	registry.Register(Region{
		ID: "eu-west-1", Name: "EU West", Provider: "aws",
		Location: "eu-west-1", Compliance: []string{"gdpr"},
		CostPerHour: 2.80,
	}, "https://eu-west.foundry.ai", "key2")

	r, ok := registry.Get("us-east-1")
	if !ok {
		t.Fatal("region not found")
	}
	if !r.HasGPU {
		t.Error("expected GPU capability")
	}

	healthy := registry.ListHealthy()
	if len(healthy) != 2 {
		t.Errorf("expected 2 healthy, got %d", len(healthy))
	}

	registry.MarkUnhealthy("eu-west-1")
	healthy = registry.ListHealthy()
	if len(healthy) != 1 {
		t.Errorf("expected 1 healthy, got %d", len(healthy))
	}
}

func TestDataResidencyPolicy(t *testing.T) {
	policy := &DataResidencyPolicy{
		Rules: []ResidencyRule{
			{
				DataType:       "pii",
				AllowedRegions: []string{"eu-west-1", "eu-central-1"},
				Compliance:     []string{"gdpr"},
			},
			{
				DataType:      "health",
				DeniedRegions: []string{"cn-north-1"},
				Compliance:    []string{"hipaa"},
			},
		},
	}

	// EU region with GDPR is allowed for PII
	err := policy.CheckResidency("eu-west-1", "pii", []string{"gdpr"})
	if err != nil {
		t.Errorf("expected EU allowed for PII: %v", err)
	}

	// US region not allowed for PII
	err = policy.CheckResidency("us-east-1", "pii", []string{"hipaa"})
	if err == nil {
		t.Error("expected US denied for PII")
	}

	// CN denied for health
	err = policy.CheckResidency("cn-north-1", "health", []string{"hipaa"})
	if err == nil {
		t.Error("expected CN denied for health data")
	}
}

func TestTrafficBalancer(t *testing.T) {
	logger := slog.Default()
	registry := NewRegionRegistry(logger)
	registry.Register(Region{
		ID: "r1", Name: "Region 1", Provider: "aws",
		CostPerHour: 1.0, LatencyMs: 50, Capacity: 0.3,
	}, "http://r1.test", "")
	registry.Register(Region{
		ID: "r2", Name: "Region 2", Provider: "gcp",
		CostPerHour: 2.0, LatencyMs: 100, Capacity: 0.8,
	}, "http://r2.test", "")

	balancer := NewTrafficBalancer(registry, logger)
	selected, err := balancer.SelectRegion(&PlacementPolicy{OptimizeFor: "cost"})
	if err != nil {
		t.Fatalf("SelectRegion: %v", err)
	}
	if selected == "" {
		t.Error("expected a selected region")
	}
}

func TestFederationCostTracker(t *testing.T) {
	tracker := NewFederationCostTracker()
	tracker.Record("us-east-1", 1.50)
	tracker.Record("us-east-1", 0.50)
	tracker.Record("eu-west-1", 2.00)

	costs := tracker.GetCosts()
	if costs["us-east-1"] != 2.0 {
		t.Errorf("expected 2.0 for us-east-1, got %f", costs["us-east-1"])
	}
	if costs["eu-west-1"] != 2.0 {
		t.Errorf("expected 2.0 for eu-west-1, got %f", costs["eu-west-1"])
	}
}
