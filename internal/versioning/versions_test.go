package versioning

import (
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func newTestStore() *VersionStore {
	return NewVersionStore(slog.Default())
}

func TestStoreAndGetVersion(t *testing.T) {
	s := newTestStore()
	wf := &model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"}
	if err := s.Store(wf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := s.GetVersion("test-wf", "v1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "wf-1" {
		t.Errorf("expected wf-1, got %s", got.ID)
	}
}

func TestStore_DuplicateVersion(t *testing.T) {
	s := newTestStore()
	wf1 := &model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"}
	wf2 := &model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v1"}
	if err := s.Store(wf1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := s.Store(wf2); err == nil {
		t.Error("expected error for duplicate version")
	}
}

func TestListVersions(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})
	_ = s.Store(&model.Workflow{ID: "wf-3", Name: "other-wf", Version: "v1"})

	versions := s.ListVersions("test-wf")
	if len(versions) != 2 {
		t.Errorf("expected 2 versions, got %d", len(versions))
	}
}

func TestListVersions_Empty(t *testing.T) {
	s := newTestStore()
	versions := s.ListVersions("nonexistent")
	if len(versions) != 0 {
		t.Errorf("expected 0 versions, got %d", len(versions))
	}
}

func TestLatestVersion(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})

	latest, err := s.LatestVersion("test-wf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if latest.Version != "v2" {
		t.Errorf("expected v2, got %s", latest.Version)
	}
}

func TestLatestVersion_NoVersions(t *testing.T) {
	s := newTestStore()
	_, err := s.LatestVersion("nonexistent")
	if err == nil {
		t.Error("expected error for no versions")
	}
}

func TestGetVersion_NotFound(t *testing.T) {
	s := newTestStore()
	_, err := s.GetVersion("test-wf", "v99")
	if err == nil {
		t.Error("expected error for missing version")
	}
}

func TestSetCanary_ValidConfig(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})

	err := s.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: "wf-1", Version: "v1", Weight: 0.8},
			{WorkflowID: "wf-2", Version: "v2", Weight: 0.2},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetCanary_InvalidWeight(t *testing.T) {
	s := newTestStore()

	// Weight > 1
	err := s.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: "wf-1", Weight: 1.5},
		},
	})
	if err == nil {
		t.Error("expected error for weight > 1")
	}

	// Negative weight
	err = s.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: "wf-1", Weight: -0.5},
		},
	})
	if err == nil {
		t.Error("expected error for negative weight")
	}

	// Weights don't sum to 1.0
	err = s.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: "wf-1", Weight: 0.3},
			{WorkflowID: "wf-2", Weight: 0.3},
		},
	})
	if err == nil {
		t.Error("expected error for weights not summing to 1.0")
	}
}

func TestRemoveCanary(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})

	_ = s.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: "wf-1", Weight: 0.5},
			{WorkflowID: "wf-2", Weight: 0.5},
		},
	})
	s.RemoveCanary("test-wf")

	// After removal, should route to latest
	id, err := s.RouteCanary("test-wf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "wf-2" {
		t.Errorf("expected wf-2 (latest), got %s", id)
	}
}

func TestRecordExecution(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})

	s.RecordExecution("wf-1", true, 0.05, 100*time.Millisecond)
	s.RecordExecution("wf-1", true, 0.03, 80*time.Millisecond)
	s.RecordExecution("wf-1", false, 0.10, 200*time.Millisecond)

	m := s.GetMetrics("wf-1")
	if m == nil {
		t.Fatal("expected metrics")
	}
	if m.TotalRuns != 3 {
		t.Errorf("expected 3 runs, got %d", m.TotalRuns)
	}
	if m.Successes != 2 {
		t.Errorf("expected 2 successes, got %d", m.Successes)
	}
	if m.Failures != 1 {
		t.Errorf("expected 1 failure, got %d", m.Failures)
	}
}

func TestGetMetrics(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})

	s.RecordExecution("wf-1", true, 0.10, 100*time.Millisecond)

	m := s.GetMetrics("wf-1")
	if m == nil {
		t.Fatal("expected metrics")
	}
	if m.AvgCostUSD != 0.10 {
		t.Errorf("expected avg cost 0.10, got %f", m.AvgCostUSD)
	}
	if m.AvgLatencyMs != 100.0 {
		t.Errorf("expected avg latency 100ms, got %f", m.AvgLatencyMs)
	}
	if m.SuccessRate != 1.0 {
		t.Errorf("expected success rate 1.0, got %f", m.SuccessRate)
	}
}

func TestGetMetrics_NotFound(t *testing.T) {
	s := newTestStore()
	m := s.GetMetrics("nonexistent")
	if m != nil {
		t.Error("expected nil metrics for unknown workflow")
	}
}

func TestCompareVersions(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})

	s.RecordExecution("wf-1", true, 0.05, 100*time.Millisecond)
	s.RecordExecution("wf-2", false, 0.10, 200*time.Millisecond)

	comparison := s.CompareVersions("test-wf")
	if len(comparison) != 2 {
		t.Fatalf("expected 2 versions in comparison, got %d", len(comparison))
	}
}

func TestCompareVersions_Empty(t *testing.T) {
	s := newTestStore()
	comparison := s.CompareVersions("nonexistent")
	if len(comparison) != 0 {
		t.Errorf("expected 0 versions, got %d", len(comparison))
	}
}

func TestRollback(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})
	_ = s.Store(&model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"})

	err := s.Rollback("test-wf", "v1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// After rollback, canary should always route to v1
	for i := 0; i < 10; i++ {
		id, err := s.RouteCanary("test-wf")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id != "wf-1" {
			t.Errorf("expected wf-1 after rollback, got %s", id)
		}
	}
}

func TestRollback_InvalidVersion(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})

	err := s.Rollback("test-wf", "v99")
	if err == nil {
		t.Error("expected error for invalid rollback version")
	}
}

func TestRouteCanary_NoCanary(t *testing.T) {
	s := newTestStore()
	_ = s.Store(&model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"})

	id, err := s.RouteCanary("test-wf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "wf-1" {
		t.Errorf("expected wf-1, got %s", id)
	}
}

func TestRouteCanary_NoVersions(t *testing.T) {
	s := newTestStore()
	_, err := s.RouteCanary("nonexistent")
	if err == nil {
		t.Error("expected error for no versions")
	}
}

func TestRecordExecution_NewWorkflow(t *testing.T) {
	s := newTestStore()
	// Record for a workflow not stored via Store()
	s.RecordExecution("unknown-wf", true, 0.01, 50*time.Millisecond)
	m := s.GetMetrics("unknown-wf")
	if m == nil {
		t.Fatal("expected metrics even for unregistered workflow")
	}
	if m.TotalRuns != 1 {
		t.Errorf("expected 1 run, got %d", m.TotalRuns)
	}
}
