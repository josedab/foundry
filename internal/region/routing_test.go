package region

import (
	"context"
	"sync"
	"testing"
)

func TestFilterByModel_MatchingModel(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: true, Models: []string{"gpt-4o", "gpt-3.5-turbo"}, LatencyMs: 10})
	router.RegisterRegion(&Region{ID: "r2", Available: true, Models: []string{"claude-3"}, LatencyMs: 20})

	config := &RegionConfig{PrimaryRegion: "r1"}
	result, err := router.RouteStep(context.Background(), "step-1", "gpt-4o", config)
	if err != nil {
		t.Fatal(err)
	}
	if result.Region != "r1" {
		t.Errorf("expected r1, got %s", result.Region)
	}
}

func TestFilterByModel_NoMatch(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: true, Models: []string{"claude-3"}, LatencyMs: 10})

	config := &RegionConfig{PrimaryRegion: "r1"}
	result, err := router.RouteStep(context.Background(), "step-1", "gpt-4o", config)
	if err != nil {
		t.Fatal(err)
	}
	// Falls back to primary when no model matches
	if result.Reason != "fallback_no_model_match" {
		t.Errorf("expected fallback reason, got %q", result.Reason)
	}
}

func TestFilterByModel_EmptyModelsKeepsAll(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: true, Models: []string{}, LatencyMs: 10})
	router.RegisterRegion(&Region{ID: "r2", Available: true, Models: nil, LatencyMs: 20})

	config := &RegionConfig{PrimaryRegion: "r1"}
	result, err := router.RouteStep(context.Background(), "step-1", "any-model", config)
	if err != nil {
		t.Fatal(err)
	}
	// Regions with empty models list should be included (wildcard behavior)
	if result.Region == "" {
		t.Error("expected a region")
	}
}

func TestFilterByModel_EmptyModelName(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: true, Models: []string{"gpt-4o"}, LatencyMs: 10})
	router.RegisterRegion(&Region{ID: "r2", Available: true, Models: []string{"claude-3"}, LatencyMs: 20})

	config := &RegionConfig{PrimaryRegion: "r1"}
	result, err := router.RouteStep(context.Background(), "step-1", "", config)
	if err != nil {
		t.Fatal(err)
	}
	// Empty model name should skip model filtering, pick lowest latency
	if result.Region != "r1" {
		t.Errorf("expected r1 (lowest latency), got %s", result.Region)
	}
}

func TestListRegions(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: true})
	router.RegisterRegion(&Region{ID: "r2", Available: true})
	router.RegisterRegion(&Region{ID: "r3", Available: false})

	regions := router.ListRegions()
	if len(regions) != 3 {
		t.Errorf("expected 3 regions, got %d", len(regions))
	}

	// Verify it's a copy
	regions = append(regions, &Region{ID: "r4"})
	if len(router.ListRegions()) != 3 {
		t.Error("ListRegions should return a copy")
	}
}

func TestListRegions_Empty(t *testing.T) {
	router := NewRouter(testLogger())
	regions := router.ListRegions()
	if len(regions) != 0 {
		t.Errorf("expected 0 regions, got %d", len(regions))
	}
}

func TestGetRegion_Valid(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "us-east-1", Name: "US East"})

	reg, ok := router.GetRegion("us-east-1")
	if !ok {
		t.Error("expected true for registered region")
	}
	if reg.Name != "US East" {
		t.Errorf("name = %q", reg.Name)
	}
}

func TestGetRegion_Unknown(t *testing.T) {
	router := NewRouter(testLogger())
	_, ok := router.GetRegion("nonexistent")
	if ok {
		t.Error("expected false for unknown region")
	}
}

func TestSelectLowestLatency(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "slow", Available: true, LatencyMs: 200})
	router.RegisterRegion(&Region{ID: "fast", Available: true, LatencyMs: 5})
	router.RegisterRegion(&Region{ID: "mid", Available: true, LatencyMs: 50})

	config := &RegionConfig{PrimaryRegion: "slow"}
	result, err := router.RouteStep(context.Background(), "step-1", "", config)
	if err != nil {
		t.Fatal(err)
	}
	if result.Region != "fast" {
		t.Errorf("expected fastest region, got %s", result.Region)
	}
}

func TestConcurrentReads(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = router.ListRegions()
			_, _ = router.GetRegion("us-east-1")
			_, _ = router.RouteStep(context.Background(), "step", "", nil)
		}()
	}
	wg.Wait()
}

func TestDelegator_UnavailableRegion(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterRegion(&Region{ID: "r1", Available: false})

	delegator := NewDelegator(router, testLogger())
	_, err := delegator.Delegate(context.Background(), "r1", "exec", "step", nil)
	if err == nil {
		t.Error("expected error for unavailable region")
	}
}

func TestRegisterDefaults_Count(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()
	regions := router.ListRegions()
	if len(regions) != 6 {
		t.Errorf("expected 6 default regions, got %d", len(regions))
	}
}
