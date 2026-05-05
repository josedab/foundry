package collaboration

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCursorTracker(t *testing.T) {
	ct := NewCursorTracker()

	ct.UpdatePosition("session-1", "user-1", "Alice", "#3b82f6", 100, 200, "step-1", "")
	ct.UpdatePosition("session-1", "user-2", "Bob", "#ef4444", 300, 400, "step-2", "")

	positions := ct.GetPositions("session-1")
	if len(positions) != 2 {
		t.Fatalf("expected 2 positions, got %d", len(positions))
	}

	ct.RemoveUser("session-1", "user-1")
	positions = ct.GetPositions("session-1")
	if len(positions) != 1 {
		t.Fatalf("expected 1 position after remove, got %d", len(positions))
	}
}

func TestCursorTrackerCleanup(t *testing.T) {
	ct := NewCursorTracker()

	ct.UpdatePosition("s1", "u1", "User", "#000", 0, 0, "", "")
	// Manually set old timestamp
	ct.mu.Lock()
	ct.positions["s1"]["u1"].UpdatedAt = time.Now().Add(-10 * time.Minute)
	ct.mu.Unlock()

	removed := ct.CleanupStale(5 * time.Minute)
	if removed != 1 {
		t.Fatalf("expected 1 removal, got %d", removed)
	}
}

func TestApprovalManager(t *testing.T) {
	am := NewApprovalManager()

	changes, _ := json.Marshal(map[string]string{"step": "s1", "change": "model_swap"})
	req, err := am.CreateRequest("session-1", "wf-1", "alice", "Swap model", changes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Status != ApprovalPending {
		t.Fatalf("expected pending, got %s", req.Status)
	}

	// Self-review should fail
	err = am.ReviewRequest(req.ID, "alice", "looks good", true)
	if err == nil {
		t.Fatal("self-review should fail")
	}

	// Review by another user
	err = am.ReviewRequest(req.ID, "bob", "approved", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	reviewed, _ := am.GetRequest(req.ID)
	if reviewed.Status != ApprovalApproved {
		t.Fatalf("expected approved, got %s", reviewed.Status)
	}
	if reviewed.ReviewedBy != "bob" {
		t.Fatalf("expected bob, got %s", reviewed.ReviewedBy)
	}
}

func TestApprovalPendingRequests(t *testing.T) {
	am := NewApprovalManager()

	am.CreateRequest("s1", "wf-1", "alice", "change 1", nil)
	am.CreateRequest("s1", "wf-1", "alice", "change 2", nil)

	pending := am.GetPendingRequests("s1")
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(pending))
	}
}

func TestDiffWorkflowVersions(t *testing.T) {
	from := map[string]map[string]interface{}{
		"step1": {"handler": "openai/chat", "model": "gpt-4o"},
		"step2": {"handler": "internal/process"},
	}
	to := map[string]map[string]interface{}{
		"step1": {"handler": "openai/chat", "model": "gpt-4o-mini"},
		"step3": {"handler": "anthropic/chat"},
	}

	diff := DiffWorkflowVersions("wf-1", "1.0", "2.0", from, to)

	if len(diff.StepsAdded) != 1 || diff.StepsAdded[0] != "step3" {
		t.Fatalf("expected step3 added, got %v", diff.StepsAdded)
	}
	if len(diff.StepsRemoved) != 1 || diff.StepsRemoved[0] != "step2" {
		t.Fatalf("expected step2 removed, got %v", diff.StepsRemoved)
	}
	if len(diff.StepsModified) != 1 {
		t.Fatalf("expected 1 modified step, got %d", len(diff.StepsModified))
	}
	if diff.StepsModified[0].StepID != "step1" {
		t.Fatalf("expected step1 modified, got %s", diff.StepsModified[0].StepID)
	}
}

func TestFormatDiff(t *testing.T) {
	diff := &VersionDiff{
		WorkflowID:   "wf-1",
		FromVersion:  "1.0",
		ToVersion:    "2.0",
		StepsAdded:   []string{"new-step"},
		StepsRemoved: []string{"old-step"},
		StepsModified: []StepDiff{
			{StepID: "step1", Fields: []string{"model"}, Summary: "Changed: model"},
		},
	}

	output := FormatDiff(diff)
	if output == "" {
		t.Fatal("expected non-empty output")
	}
}
