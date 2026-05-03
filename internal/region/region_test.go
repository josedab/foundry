package region

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestRouter_GDPRCompliance(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	config := &RegionConfig{
		PrimaryRegion: "eu-west-1",
		ResidencyPolicy: &DataResidencyPolicy{
			RequiredCerts: []string{"GDPR"},
		},
	}

	result, err := router.RouteStep(context.Background(), "step-1", "", config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should route to an EU region with GDPR compliance
	if result.Region != "eu-west-1" && result.Region != "eu-central-1" {
		t.Errorf("expected EU region with GDPR, got %s", result.Region)
	}
}

func TestRouter_AllowedRegions(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	config := &RegionConfig{
		PrimaryRegion: "us-east-1",
		ResidencyPolicy: &DataResidencyPolicy{
			AllowedRegions: []string{"us-east-1", "us-west-2"},
		},
	}

	result, err := router.RouteStep(context.Background(), "step-1", "", config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Region != "us-east-1" && result.Region != "us-west-2" {
		t.Errorf("expected US region, got %s", result.Region)
	}
}

func TestRouter_StepOverride(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	config := &RegionConfig{
		PrimaryRegion: "us-east-1",
		ResidencyPolicy: &DataResidencyPolicy{
			Overrides: map[string]string{
				"pii-step": "eu-west-1",
			},
		},
	}

	result, err := router.RouteStep(context.Background(), "pii-step", "", config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Region != "eu-west-1" {
		t.Errorf("expected eu-west-1 from override, got %s", result.Region)
	}
	if !result.Delegated {
		t.Error("expected delegated=true for cross-region step")
	}
}

func TestRouter_DefaultNoConfig(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	result, err := router.RouteStep(context.Background(), "step-1", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Region != "us-east-1" {
		t.Errorf("expected default us-east-1, got %s", result.Region)
	}
}

func TestRouter_PreferLocal(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	config := &RegionConfig{
		PrimaryRegion: "eu-central-1",
		PreferLocal:   true,
	}

	result, err := router.RouteStep(context.Background(), "step-1", "", config)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Region != "eu-central-1" {
		t.Errorf("expected eu-central-1 (local), got %s", result.Region)
	}
}

func TestDelegator_DelegateStep(t *testing.T) {
	router := NewRouter(testLogger())
	router.RegisterDefaults()

	delegator := NewDelegator(router, testLogger())

	result, err := delegator.Delegate(context.Background(), "eu-west-1", "exec-1", "step-1", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Region != "eu-west-1" {
		t.Errorf("expected eu-west-1, got %s", result.Region)
	}
}

func TestDelegator_UnknownRegion(t *testing.T) {
	router := NewRouter(testLogger())
	delegator := NewDelegator(router, testLogger())

	_, err := delegator.Delegate(context.Background(), "unknown-region", "exec-1", "step-1", nil)
	if err == nil {
		t.Fatal("expected error for unknown region")
	}
}
