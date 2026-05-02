package replay

import (
	"context"
	"log/slog"
	"os"
	"testing"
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
	policy := RetentionPolicy{MaxAge: 0} // expire immediately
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
