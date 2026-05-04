package versioning

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestHealthMonitor_AutoRollbackOnErrorRate(t *testing.T) {
	logger := testLogger()
	store := NewVersionStore(logger)

	// Store two versions
	v1 := model.NewWorkflow("test-wf", "1.0", []model.Step{{ID: "s1", Name: "s1", Type: "cpu", Handler: "h"}})
	v2 := model.NewWorkflow("test-wf", "2.0", []model.Step{{ID: "s1", Name: "s1", Type: "cpu", Handler: "h"}})
	if err := store.Store(v1); err != nil {
		t.Fatal(err)
	}
	if err := store.Store(v2); err != nil {
		t.Fatal(err)
	}

	// Set canary: 90% v1, 10% v2
	err := store.SetCanary("test-wf", &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: v1.ID, Version: "1.0", Weight: 0.9},
			{WorkflowID: v2.ID, Version: "2.0", Weight: 0.1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Record failures for v2
	for i := 0; i < 15; i++ {
		store.RecordExecution(v2.ID, false, 0.1, 100*time.Millisecond)
	}

	// Setup monitor
	monitor := NewHealthMonitor(store, logger)
	policy := &CanaryPolicy{
		MaxErrorRate:  0.05,
		MinSampleSize: 10,
	}
	monitor.SetPolicy("test-wf", policy)

	var rollbackTriggered bool
	monitor.OnRollback(func(event RollbackEvent) {
		rollbackTriggered = true
		if event.Reason != RollbackErrorRate {
			t.Errorf("expected error_rate reason, got %s", event.Reason)
		}
	})

	// Evaluate
	monitor.evaluateAll()

	if !rollbackTriggered {
		t.Fatal("expected auto-rollback to be triggered")
	}

	// Verify canary was removed (100% to v1)
	history := monitor.GetRollbackHistory()
	if len(history) != 1 {
		t.Fatalf("expected 1 rollback event, got %d", len(history))
	}
}

func TestGradualRollout_Stages(t *testing.T) {
	logger := testLogger()
	store := NewVersionStore(logger)
	monitor := NewHealthMonitor(store, logger)

	v1 := model.NewWorkflow("test-wf", "1.0", []model.Step{{ID: "s1", Name: "s1", Type: "cpu", Handler: "h"}})
	v2 := model.NewWorkflow("test-wf", "2.0", []model.Step{{ID: "s1", Name: "s1", Type: "cpu", Handler: "h"}})
	store.Store(v1)
	store.Store(v2)

	gr := NewGradualRollout(store, monitor, logger)
	plan, err := gr.StartRollout("test-wf", "2.0", "1.0", nil)
	if err != nil {
		t.Fatal(err)
	}

	if plan.CurrentStage != 0 {
		t.Fatalf("expected stage 0, got %d", plan.CurrentStage)
	}

	// Advance through stages
	for i := 0; i < 4; i++ {
		if _, err := gr.AdvanceStage(plan.WorkflowName); err != nil {
			t.Fatalf("stage %d advance failed: %v", i+1, err)
		}
	}

	updatedPlan := gr.GetPlan(plan.WorkflowName)
	if updatedPlan.CurrentStage != 4 {
		t.Fatalf("expected stage 4, got %d", updatedPlan.CurrentStage)
	}

	// Should fail at final stage
	if _, err := gr.AdvanceStage(plan.WorkflowName); err == nil {
		t.Fatal("expected error at final stage")
	}
}
