package replay

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func setupReplayManager(t *testing.T) (*ReplayManager, *Engine) {
	t.Helper()
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), slog.Default())
	debugger := NewDebugger(slog.Default())
	return NewReplayManager(engine, debugger), engine
}

func seedExecution(t *testing.T, engine *Engine, execID string, steps int) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < steps; i++ {
		stepID := "step-" + string(rune('a'+i))
		engine.RecordSnapshot(ctx, execID, "wf1", stepID, "after_step",
			json.RawMessage(`{"in":"data"}`),
			json.RawMessage(`{"out":"result"}`),
			0.01, float64(i+1)*0.01, "completed")
	}
}

func TestCreateReplay_ExactMode(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	seedExecution(t, engine, "exec-1", 3)

	result, err := mgr.CreateReplay(context.Background(), ReplayRequest{
		ExecutionID: "exec-1",
		Mode:        ReplayModeExact,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != ReplayModeExact {
		t.Fatalf("expected exact mode, got %s", result.Mode)
	}
	if result.OriginalExecID != "exec-1" {
		t.Fatalf("expected exec-1, got %s", result.OriginalExecID)
	}
	if result.NewExecutionID == "" {
		t.Fatal("expected new execution ID")
	}
	if result.Status != "created" {
		t.Fatalf("expected created status, got %s", result.Status)
	}
	if len(result.MutatedSteps) != 0 {
		t.Fatalf("expected no mutated steps in exact mode, got %d", len(result.MutatedSteps))
	}
}

func TestCreateReplay_ForkMode(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	seedExecution(t, engine, "exec-1", 3)

	result, err := mgr.CreateReplay(context.Background(), ReplayRequest{
		ExecutionID: "exec-1",
		Mode:        ReplayModeFork,
		MutatedInputs: map[string]json.RawMessage{
			"step-a": json.RawMessage(`{"new":"input"}`),
			"step-b": json.RawMessage(`{"other":"input"}`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != ReplayModeFork {
		t.Fatalf("expected fork mode, got %s", result.Mode)
	}
	if len(result.MutatedSteps) != 2 {
		t.Fatalf("expected 2 mutated steps, got %d", len(result.MutatedSteps))
	}
}

func TestCreateReplay_DefaultMode(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	seedExecution(t, engine, "exec-1", 1)

	result, err := mgr.CreateReplay(context.Background(), ReplayRequest{
		ExecutionID: "exec-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != ReplayModeExact {
		t.Fatalf("expected default exact mode, got %s", result.Mode)
	}
}

func TestCreateReplay_MissingExecutionID(t *testing.T) {
	mgr, _ := setupReplayManager(t)
	_, err := mgr.CreateReplay(context.Background(), ReplayRequest{})
	if err == nil {
		t.Fatal("expected error for missing execution_id")
	}
}

func TestCreateReplay_NoSnapshots(t *testing.T) {
	mgr, _ := setupReplayManager(t)
	_, err := mgr.CreateReplay(context.Background(), ReplayRequest{
		ExecutionID: "nonexistent",
	})
	if err == nil {
		t.Fatal("expected error for execution with no snapshots")
	}
}

func TestGetReplay(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	seedExecution(t, engine, "exec-1", 2)

	result, _ := mgr.CreateReplay(context.Background(), ReplayRequest{
		ExecutionID: "exec-1",
	})

	got, err := mgr.GetReplay(result.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != result.ID {
		t.Fatalf("expected %s, got %s", result.ID, got.ID)
	}
}

func TestGetReplay_NotFound(t *testing.T) {
	mgr, _ := setupReplayManager(t)
	_, err := mgr.GetReplay("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent replay")
	}
}

func TestCompareBranches(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	ctx := context.Background()

	// Seed two executions with some overlapping steps
	engine.RecordSnapshot(ctx, "orig", "wf1", "step-a", "after_step",
		nil, json.RawMessage(`"output-a"`), 0.01, 0.01, "completed")
	engine.RecordSnapshot(ctx, "orig", "wf1", "step-b", "after_step",
		nil, json.RawMessage(`"output-b"`), 0.02, 0.03, "completed")
	// Add a small delay so Duration is non-zero
	time.Sleep(1 * time.Millisecond)

	engine.RecordSnapshot(ctx, "branch", "wf1", "step-a", "after_step",
		nil, json.RawMessage(`"output-a-modified"`), 0.015, 0.015, "completed")
	engine.RecordSnapshot(ctx, "branch", "wf1", "step-b", "after_step",
		nil, json.RawMessage(`"output-b"`), 0.02, 0.035, "completed")

	comp, err := mgr.CompareBranches(ctx, "orig", "branch")
	if err != nil {
		t.Fatal(err)
	}
	if comp.OriginalExecID != "orig" {
		t.Fatalf("expected orig, got %s", comp.OriginalExecID)
	}
	if comp.BranchExecID != "branch" {
		t.Fatalf("expected branch, got %s", comp.BranchExecID)
	}
	if len(comp.StepDiffs) != 2 {
		t.Fatalf("expected 2 step diffs, got %d", len(comp.StepDiffs))
	}

	changedCount := 0
	for _, diff := range comp.StepDiffs {
		if diff.OutputChanged {
			changedCount++
		}
	}
	if changedCount != 1 {
		t.Fatalf("expected 1 changed step, got %d", changedCount)
	}

	if comp.Summary == "" {
		t.Fatal("expected non-empty summary")
	}
}

func TestCompareBranches_IdenticalBranches(t *testing.T) {
	mgr, engine := setupReplayManager(t)
	ctx := context.Background()

	engine.RecordSnapshot(ctx, "exec", "wf1", "step-a", "after_step",
		nil, json.RawMessage(`"same"`), 0.01, 0.01, "completed")

	comp, err := mgr.CompareBranches(ctx, "exec", "exec")
	if err != nil {
		t.Fatal(err)
	}
	if comp.CostDiff != 0 {
		t.Fatalf("expected 0 cost diff, got %f", comp.CostDiff)
	}
	for _, diff := range comp.StepDiffs {
		if diff.OutputChanged {
			t.Fatal("expected no changes for identical branches")
		}
	}
}

func TestIndexSnapshotsByStep(t *testing.T) {
	snapshots := []Snapshot{
		{StepID: "a", Phase: "before_step"},
		{StepID: "a", Phase: "after_step", StepOutput: json.RawMessage(`"out-a"`)},
		{StepID: "b", Phase: "after_step", StepOutput: json.RawMessage(`"out-b"`)},
	}

	indexed := indexSnapshotsByStep(snapshots)
	if len(indexed) != 2 {
		t.Fatalf("expected 2 after_step entries, got %d", len(indexed))
	}
	if indexed["a"] == nil || indexed["b"] == nil {
		t.Fatal("expected both step-a and step-b")
	}
}
