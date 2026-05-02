package versioning

import (
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestCanaryRouter(t *testing.T) {
	logger := slog.Default()
	store := NewVersionStore(logger)
	router := NewCanaryRouter(store, logger)

	wf1 := &model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"}
	wf2 := &model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"}

	if err := store.Store(wf1); err != nil {
		t.Fatal(err)
	}
	if err := store.Store(wf2); err != nil {
		t.Fatal(err)
	}

	// Without canary, should route to latest
	id, err := router.Route("test-wf")
	if err != nil {
		t.Fatal(err)
	}
	if id != "wf-2" {
		t.Errorf("expected wf-2 (latest), got %s", id)
	}

	// Set traffic split
	err = router.SetTrafficSplit("test-wf", map[string]float64{
		"v1": 0.9,
		"v2": 0.1,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Route many times and verify distribution
	counts := map[string]int{"wf-1": 0, "wf-2": 0}
	for i := 0; i < 1000; i++ {
		id, err := router.Route("test-wf")
		if err != nil {
			t.Fatal(err)
		}
		counts[id]++
	}
	// v1 should get ~90%
	if counts["wf-1"] < 800 {
		t.Errorf("v1 should get ~90%% traffic, got %d/1000", counts["wf-1"])
	}

	// Promote v2
	if err := router.PromoteVersion("test-wf", "v2"); err != nil {
		t.Fatal(err)
	}
	id, err = router.Route("test-wf")
	if err != nil {
		t.Fatal(err)
	}
	if id != "wf-2" {
		t.Errorf("after promote, expected wf-2, got %s", id)
	}
}

func TestVersionDashboard(t *testing.T) {
	logger := slog.Default()
	store := NewVersionStore(logger)
	dash := NewVersionDashboard(100)

	wf1 := &model.Workflow{ID: "wf-1", Name: "test-wf", Version: "v1"}
	wf2 := &model.Workflow{ID: "wf-2", Name: "test-wf", Version: "v2"}
	_ = store.Store(wf1)
	_ = store.Store(wf2)

	// Record some executions
	store.RecordExecution("wf-1", true, 0.05, 100*time.Millisecond)
	store.RecordExecution("wf-1", true, 0.03, 80*time.Millisecond)
	store.RecordExecution("wf-2", false, 0.10, 200*time.Millisecond)

	// Record snapshot
	m1 := store.GetMetrics("wf-1")
	dash.RecordSnapshot("wf-1", m1)

	history := dash.GetHistory("wf-1")
	if len(history) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(history))
	}
	if history[0].TotalRuns != 2 {
		t.Errorf("expected 2 runs, got %d", history[0].TotalRuns)
	}

	// Compare versions
	comp := dash.CompareVersions(store, "test-wf")
	if len(comp.Versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(comp.Versions))
	}
	if comp.Versions[0].SuccessRate != 1.0 {
		t.Errorf("v1 success rate should be 1.0, got %f", comp.Versions[0].SuccessRate)
	}
	if comp.Versions[1].SuccessRate != 0.0 {
		t.Errorf("v2 success rate should be 0.0, got %f", comp.Versions[1].SuccessRate)
	}
}

func TestVersionDashboardMaxHistory(t *testing.T) {
	dash := NewVersionDashboard(5)
	metrics := &VersionMetrics{TotalRuns: 1, Successes: 1, SuccessRate: 1.0}

	for i := 0; i < 10; i++ {
		dash.RecordSnapshot("wf-1", metrics)
	}

	history := dash.GetHistory("wf-1")
	if len(history) != 5 {
		t.Errorf("expected max 5 snapshots, got %d", len(history))
	}
}
