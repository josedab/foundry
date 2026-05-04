package replay

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	store := NewInMemorySnapshotStore()
	return NewEngine(store, DefaultRetentionPolicy(), slog.Default())
}

func seedSnapshots(t *testing.T, ctx context.Context, engine *Engine, executionID string, steps []string) {
	t.Helper()
	base := time.Now()
	for i, step := range steps {
		before := &Snapshot{
			ID:          step + "-before",
			ExecutionID: executionID,
			WorkflowID:  "wf-1",
			StepID:      step,
			Phase:       "before_step",
			StepInput:   json.RawMessage(`{"key":"` + step + `"}`),
			StepCost:    0,
			StepStatus:  "running",
			TotalCost:   float64(i),
			Timestamp:   base.Add(time.Duration(i*2) * time.Second),
			Metadata:    map[string]string{"step": step},
		}
		after := &Snapshot{
			ID:          step + "-after",
			ExecutionID: executionID,
			WorkflowID:  "wf-1",
			StepID:      step,
			Phase:       "after_step",
			StepOutput:  json.RawMessage(`{"result":"done-` + step + `"}`),
			StepCost:    1.5,
			StepStatus:  "completed",
			TotalCost:   float64(i) + 1.5,
			Timestamp:   base.Add(time.Duration(i*2+1) * time.Second),
			Metadata:    map[string]string{"step": step},
		}
		if err := engine.store.SaveSnapshot(ctx, before); err != nil {
			t.Fatalf("seed snapshot before %s: %v", step, err)
		}
		if err := engine.store.SaveSnapshot(ctx, after); err != nil {
			t.Fatalf("seed snapshot after %s: %v", step, err)
		}
	}
}

func TestVisualDebugger_BuildDAGLayout(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	execID := "exec-dag-1"
	steps := []string{"step-a", "step-b", "step-c"}
	seedSnapshots(t, ctx, engine, execID, steps)

	layout, err := vd.BuildDAGLayout(ctx, execID)
	if err != nil {
		t.Fatalf("BuildDAGLayout failed: %v", err)
	}

	if layout.ExecutionID != execID {
		t.Errorf("expected execution_id %s, got %s", execID, layout.ExecutionID)
	}
	if len(layout.Nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(layout.Nodes))
	}
	if len(layout.Edges) != 2 {
		t.Fatalf("expected 2 edges, got %d", len(layout.Edges))
	}

	for _, node := range layout.Nodes {
		if node.Status != DAGNodeCompleted {
			t.Errorf("node %s: expected status completed, got %s", node.StepID, node.Status)
		}
		if node.Cost != 1.5 {
			t.Errorf("node %s: expected cost 1.5, got %f", node.StepID, node.Cost)
		}
	}

	// Verify edges connect consecutive steps.
	if layout.Edges[0].SourceID != "step-a" || layout.Edges[0].TargetID != "step-b" {
		t.Errorf("edge 0: expected step-a -> step-b, got %s -> %s", layout.Edges[0].SourceID, layout.Edges[0].TargetID)
	}
	if layout.Edges[1].SourceID != "step-b" || layout.Edges[1].TargetID != "step-c" {
		t.Errorf("edge 1: expected step-b -> step-c, got %s -> %s", layout.Edges[1].SourceID, layout.Edges[1].TargetID)
	}
}

func TestVisualDebugger_BuildDAGLayout_Empty(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	_, err := vd.BuildDAGLayout(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for empty execution, got nil")
	}
}

func TestVisualDebugger_InspectStep(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	execID := "exec-inspect-1"
	seedSnapshots(t, ctx, engine, execID, []string{"step-x", "step-y"})

	detail, err := vd.InspectStep(ctx, execID, "step-x")
	if err != nil {
		t.Fatalf("InspectStep failed: %v", err)
	}

	if detail.StepID != "step-x" {
		t.Errorf("expected step_id step-x, got %s", detail.StepID)
	}
	if detail.Status != DAGNodeCompleted {
		t.Errorf("expected status completed, got %s", detail.Status)
	}
	if len(detail.Snapshots) != 2 {
		t.Errorf("expected 2 snapshots, got %d", len(detail.Snapshots))
	}
	if detail.Cost != 1.5 {
		t.Errorf("expected cost 1.5, got %f", detail.Cost)
	}
	if detail.DurationMs <= 0 {
		t.Errorf("expected positive duration, got %d", detail.DurationMs)
	}
}

func TestVisualDebugger_InspectStep_NotFound(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	execID := "exec-inspect-2"
	seedSnapshots(t, ctx, engine, execID, []string{"step-exists"})

	_, err := vd.InspectStep(ctx, execID, "step-missing")
	if err == nil {
		t.Fatal("expected error for missing step, got nil")
	}
}

func TestCheckpointManager_CreateAndGet(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	cm := NewCheckpointManager(engine, debugger, slog.Default())

	execID := "exec-cp-1"
	seedSnapshots(t, ctx, engine, execID, []string{"s1", "s2", "s3"})

	cp, err := cm.CreateCheckpoint(ctx, execID, "s2", "before-s3")
	if err != nil {
		t.Fatalf("CreateCheckpoint failed: %v", err)
	}

	if cp.ExecutionID != execID {
		t.Errorf("expected execution_id %s, got %s", execID, cp.ExecutionID)
	}
	if cp.StepID != "s2" {
		t.Errorf("expected step_id s2, got %s", cp.StepID)
	}
	if cp.Label != "before-s3" {
		t.Errorf("expected label before-s3, got %s", cp.Label)
	}
	if len(cp.Snapshots) == 0 {
		t.Fatal("expected snapshots in checkpoint")
	}

	// Verify GetCheckpoint.
	fetched, err := cm.GetCheckpoint(cp.ID)
	if err != nil {
		t.Fatalf("GetCheckpoint failed: %v", err)
	}
	if fetched.ID != cp.ID {
		t.Errorf("expected checkpoint id %s, got %s", cp.ID, fetched.ID)
	}
}

func TestCheckpointManager_GetNotFound(t *testing.T) {
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	cm := NewCheckpointManager(engine, debugger, slog.Default())

	_, err := cm.GetCheckpoint("nonexistent")
	if err == nil {
		t.Fatal("expected error for missing checkpoint, got nil")
	}
}

func TestCheckpointManager_ListCheckpoints(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	cm := NewCheckpointManager(engine, debugger, slog.Default())

	execID := "exec-list-1"
	seedSnapshots(t, ctx, engine, execID, []string{"s1", "s2", "s3"})

	_, err := cm.CreateCheckpoint(ctx, execID, "s1", "cp-1")
	if err != nil {
		t.Fatalf("CreateCheckpoint 1 failed: %v", err)
	}
	_, err = cm.CreateCheckpoint(ctx, execID, "s2", "cp-2")
	if err != nil {
		t.Fatalf("CreateCheckpoint 2 failed: %v", err)
	}

	list := cm.ListCheckpoints(execID)
	if len(list) != 2 {
		t.Fatalf("expected 2 checkpoints, got %d", len(list))
	}

	// Verify ordering.
	if !list[0].CreatedAt.Before(list[1].CreatedAt) && !list[0].CreatedAt.Equal(list[1].CreatedAt) {
		t.Error("expected checkpoints ordered by created_at")
	}

	// Verify filtering.
	other := cm.ListCheckpoints("other-exec")
	if len(other) != 0 {
		t.Errorf("expected 0 checkpoints for other execution, got %d", len(other))
	}
}

func TestCheckpointManager_ReplayFromCheckpoint(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	cm := NewCheckpointManager(engine, debugger, slog.Default())

	execID := "exec-replay-1"
	seedSnapshots(t, ctx, engine, execID, []string{"s1", "s2"})

	cp, err := cm.CreateCheckpoint(ctx, execID, "s1", "replay-point")
	if err != nil {
		t.Fatalf("CreateCheckpoint failed: %v", err)
	}

	result, err := cm.ReplayFromCheckpoint(ctx, cp.ID)
	if err != nil {
		t.Fatalf("ReplayFromCheckpoint failed: %v", err)
	}

	if result.CheckpointID != cp.ID {
		t.Errorf("expected checkpoint_id %s, got %s", cp.ID, result.CheckpointID)
	}
	if result.ExecutionID != execID {
		t.Errorf("expected execution_id %s, got %s", execID, result.ExecutionID)
	}
	if result.NewExecutionID == "" {
		t.Error("expected non-empty new_execution_id")
	}
	if result.NewExecutionID == execID {
		t.Error("new_execution_id should differ from original")
	}
	if result.Status != "restored" {
		t.Errorf("expected status restored, got %s", result.Status)
	}
	if result.RestoredSteps == 0 {
		t.Error("expected restored steps > 0")
	}

	// Verify snapshots were saved under new execution.
	newSnapshots, err := engine.store.GetTimeline(ctx, result.NewExecutionID)
	if err != nil {
		t.Fatalf("get new timeline: %v", err)
	}
	if len(newSnapshots) == 0 {
		t.Fatal("expected snapshots in new execution")
	}
}

func TestCheckpointManager_ReplayNotFound(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	cm := NewCheckpointManager(engine, debugger, slog.Default())

	_, err := cm.ReplayFromCheckpoint(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing checkpoint, got nil")
	}
}

func TestVisualDebugger_GetExecutionTimeline(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	execID := "exec-timeline-1"
	seedSnapshots(t, ctx, engine, execID, []string{"t1", "t2", "t3"})

	timeline, err := vd.GetExecutionTimeline(ctx, execID)
	if err != nil {
		t.Fatalf("GetExecutionTimeline failed: %v", err)
	}

	if timeline.ExecutionID != execID {
		t.Errorf("expected execution_id %s, got %s", execID, timeline.ExecutionID)
	}
	// 3 steps × 2 snapshots each = 6 events.
	if len(timeline.Events) != 6 {
		t.Fatalf("expected 6 events, got %d", len(timeline.Events))
	}
	if timeline.TotalCost <= 0 {
		t.Errorf("expected positive total cost, got %f", timeline.TotalCost)
	}
	if timeline.DurationMs <= 0 {
		t.Errorf("expected positive duration, got %d", timeline.DurationMs)
	}

	// Verify cumulative cost increases.
	for i := 1; i < len(timeline.Events); i++ {
		if timeline.Events[i].TotalCost < timeline.Events[i-1].TotalCost {
			t.Errorf("event %d: total cost should not decrease (%f < %f)", i, timeline.Events[i].TotalCost, timeline.Events[i-1].TotalCost)
		}
	}
}

func TestVisualDebugger_GetExecutionTimeline_Empty(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	_, err := vd.GetExecutionTimeline(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for empty execution, got nil")
	}
}

func TestMapStepStatus(t *testing.T) {
	tests := []struct {
		input    string
		expected DAGNodeStatus
	}{
		{"completed", DAGNodeCompleted},
		{"success", DAGNodeCompleted},
		{"running", DAGNodeRunning},
		{"in_progress", DAGNodeRunning},
		{"failed", DAGNodeFailed},
		{"error", DAGNodeFailed},
		{"skipped", DAGNodeSkipped},
		{"unknown", DAGNodePending},
		{"", DAGNodePending},
	}

	for _, tc := range tests {
		got := mapStepStatus(tc.input)
		if got != tc.expected {
			t.Errorf("mapStepStatus(%q) = %s, want %s", tc.input, got, tc.expected)
		}
	}
}

func TestDAGLayout_NodePositions(t *testing.T) {
	ctx := context.Background()
	engine := newTestEngine(t)
	debugger := NewDebugger(slog.Default())
	vd := NewVisualDebugger(engine, debugger, slog.Default())

	execID := "exec-pos-1"
	steps := []string{"a", "b", "c", "d", "e"}
	seedSnapshots(t, ctx, engine, execID, steps)

	layout, err := vd.BuildDAGLayout(ctx, execID)
	if err != nil {
		t.Fatalf("BuildDAGLayout failed: %v", err)
	}

	if len(layout.Nodes) != 5 {
		t.Fatalf("expected 5 nodes, got %d", len(layout.Nodes))
	}

	// 5 nodes with nodesPerRow=4: first row has 4, second row has 1.
	// Verify no two nodes share the same (x, y).
	positions := make(map[[2]float64]bool)
	for _, n := range layout.Nodes {
		pos := [2]float64{n.X, n.Y}
		if positions[pos] {
			t.Errorf("duplicate position (%f, %f) for node %s", n.X, n.Y, n.StepID)
		}
		positions[pos] = true
	}

	if layout.Width <= 0 || layout.Height <= 0 {
		t.Errorf("layout dimensions should be positive: width=%f height=%f", layout.Width, layout.Height)
	}
}
