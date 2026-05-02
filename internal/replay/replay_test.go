package replay

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
)

func TestReplayEngine(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), logger)

	ctx := context.Background()
	execID := "exec-1"
	wfID := "wf-1"

	// Record snapshots
	err := engine.RecordSnapshot(ctx, execID, wfID, "step1", "before_step",
		[]byte(`{"prompt": "hello"}`), nil, 0, 0, "running")
	if err != nil {
		t.Fatalf("RecordSnapshot failed: %v", err)
	}

	err = engine.RecordSnapshot(ctx, execID, wfID, "step1", "after_step",
		nil, []byte(`{"response": "world"}`), 0.05, 0.05, "completed")
	if err != nil {
		t.Fatalf("RecordSnapshot failed: %v", err)
	}

	err = engine.RecordSnapshot(ctx, execID, wfID, "step2", "after_step",
		nil, []byte(`{"result": "done"}`), 0.10, 0.15, "completed")
	if err != nil {
		t.Fatalf("RecordSnapshot failed: %v", err)
	}

	// Get timeline
	timeline, err := engine.GetTimeline(ctx, execID)
	if err != nil {
		t.Fatalf("GetTimeline failed: %v", err)
	}
	if len(timeline.Snapshots) != 3 {
		t.Errorf("expected 3 snapshots, got %d", len(timeline.Snapshots))
	}
	if timeline.TotalCost != 0.15 {
		t.Errorf("expected total cost 0.15, got %f", timeline.TotalCost)
	}

	// Cost breakdown
	breakdown, err := engine.GetCostBreakdown(ctx, execID)
	if err != nil {
		t.Fatalf("GetCostBreakdown failed: %v", err)
	}
	if len(breakdown.Steps) != 2 {
		t.Errorf("expected 2 step costs, got %d", len(breakdown.Steps))
	}

	// Empty timeline
	emptyTimeline, err := engine.GetTimeline(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("GetTimeline for nonexistent failed: %v", err)
	}
	if len(emptyTimeline.Snapshots) != 0 {
		t.Errorf("expected 0 snapshots, got %d", len(emptyTimeline.Snapshots))
	}
}

func TestRetentionCleanup(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	policy := RetentionPolicy{MaxAge: -1 * time.Millisecond} // expire immediately
	engine := NewEngine(store, policy, logger)

	ctx := context.Background()
	_ = engine.RecordSnapshot(ctx, "exec-1", "wf-1", "step1", "after_step",
		nil, []byte(`{}`), 0.01, 0.01, "completed")

	deleted, err := engine.CleanupExpired(ctx)
	if err != nil {
		t.Fatalf("CleanupExpired failed: %v", err)
	}
	if deleted != 1 {
		t.Errorf("expected 1 deleted, got %d", deleted)
	}

	timeline, _ := engine.GetTimeline(ctx, "exec-1")
	if len(timeline.Snapshots) != 0 {
		t.Errorf("expected 0 snapshots after cleanup, got %d", len(timeline.Snapshots))
	}
}

func TestGetSnapshot_Found(t *testing.T) {
	store := NewInMemorySnapshotStore()
	ctx := context.Background()

	snap := &Snapshot{ID: "snap-1", ExecutionID: "exec-1", StepID: "step1"}
	_ = store.SaveSnapshot(ctx, snap)

	got, err := store.GetSnapshot(ctx, "snap-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.StepID != "step1" {
		t.Errorf("expected step1, got %s", got.StepID)
	}
}

func TestGetSnapshot_NotFound(t *testing.T) {
	store := NewInMemorySnapshotStore()
	_, err := store.GetSnapshot(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing snapshot")
	}
}

func TestGetTimeline_NoSnapshots(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), logger)

	timeline, err := engine.GetTimeline(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if timeline.ExecutionID != "nonexistent" {
		t.Errorf("expected execution ID nonexistent, got %s", timeline.ExecutionID)
	}
	if len(timeline.Snapshots) != 0 {
		t.Errorf("expected 0 snapshots, got %d", len(timeline.Snapshots))
	}
}

func TestGetCostBreakdown_NoSnapshots(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), logger)

	breakdown, err := engine.GetCostBreakdown(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if breakdown.TotalCost != 0 {
		t.Errorf("expected 0 total cost, got %f", breakdown.TotalCost)
	}
	if len(breakdown.Steps) != 0 {
		t.Errorf("expected 0 steps, got %d", len(breakdown.Steps))
	}
}

func TestGetCostBreakdown_BeforeStepIgnored(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), logger)
	ctx := context.Background()

	// before_step snapshots should not count toward cost
	_ = engine.RecordSnapshot(ctx, "exec-1", "wf-1", "step1", "before_step",
		nil, nil, 0.10, 0, "running")
	_ = engine.RecordSnapshot(ctx, "exec-1", "wf-1", "step1", "after_step",
		nil, nil, 0.05, 0.05, "completed")

	breakdown, err := engine.GetCostBreakdown(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	if breakdown.TotalCost != 0.05 {
		t.Errorf("expected 0.05 total cost, got %f", breakdown.TotalCost)
	}
}

func TestCleanupExpired_NoneExpired(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemorySnapshotStore()
	engine := NewEngine(store, DefaultRetentionPolicy(), logger)
	ctx := context.Background()

	_ = engine.RecordSnapshot(ctx, "exec-1", "wf-1", "step1", "after_step",
		nil, nil, 0.01, 0.01, "completed")

	deleted, err := engine.CleanupExpired(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 0 {
		t.Errorf("expected 0 deleted, got %d", deleted)
	}
}

func TestDefaultRetentionPolicy(t *testing.T) {
	policy := DefaultRetentionPolicy()
	if policy.MaxAge != 30*24*time.Hour {
		t.Errorf("expected 30 days, got %v", policy.MaxAge)
	}
	if policy.MaxPerExec != 1000 {
		t.Errorf("expected 1000, got %d", policy.MaxPerExec)
	}
}
