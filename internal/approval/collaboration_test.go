package approval

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestCollaborationManager_ListFiltered(t *testing.T) {
	logger := slog.Default()
	queue := NewApprovalQueue(nil, logger)
	cm := NewCollaborationManager(queue, SLAPolicy{ResponseTimeout: 1 * time.Hour}, logger)

	expires := time.Now().Add(2 * time.Hour)
	queue.Submit(context.Background(), &ApprovalRequest{
		ExecutionID: "e1", StepID: "s1",
		Title: "Review output", Status: StatusPending,
		AssignedTo: []string{"alice"}, ExpiresAt: &expires,
	})
	queue.Submit(context.Background(), &ApprovalRequest{
		ExecutionID: "e2", StepID: "s2",
		Title: "Approve cost", Status: StatusPending,
		AssignedTo: []string{"bob"},
	})

	// Filter by assignee
	items := cm.ListFiltered(context.Background(), QueueFilter{AssignedTo: "alice"})
	if len(items) != 1 {
		t.Errorf("expected 1 item for alice, got %d", len(items))
	}

	// All pending
	items = cm.ListFiltered(context.Background(), QueueFilter{Status: "pending"})
	if len(items) != 2 {
		t.Errorf("expected 2 pending items, got %d", len(items))
	}
}

func TestCollaborationManager_BulkDecide(t *testing.T) {
	logger := slog.Default()
	queue := NewApprovalQueue(nil, logger)
	cm := NewCollaborationManager(queue, SLAPolicy{}, logger)

	queue.Submit(context.Background(), &ApprovalRequest{ID: "r1", Status: StatusPending})
	queue.Submit(context.Background(), &ApprovalRequest{ID: "r2", Status: StatusPending})

	result := cm.BulkDecide(context.Background(), BulkAction{
		RequestIDs: []string{"r1", "r2"},
		Action:     ActionApprove,
		ReviewerID: "admin",
		Comment:    "Bulk approved",
	})

	if len(result.Succeeded) != 2 {
		t.Errorf("expected 2 succeeded, got %d", len(result.Succeeded))
	}
	if len(result.Failed) != 0 {
		t.Errorf("expected 0 failed, got %d", len(result.Failed))
	}
}

func TestCollaborationManager_Feedback(t *testing.T) {
	logger := slog.Default()
	queue := NewApprovalQueue(nil, logger)
	cm := NewCollaborationManager(queue, SLAPolicy{}, logger)

	cm.SubmitFeedback(StructuredFeedback{
		RequestID: "r1", ReviewerID: "alice",
		Action: ActionApprove, Rating: 4, Confidence: 0.9,
		TimeSpentSecs: 30,
	})
	cm.SubmitFeedback(StructuredFeedback{
		RequestID: "r2", ReviewerID: "bob",
		Action: ActionReject, Rating: 2, Confidence: 0.5,
		TimeSpentSecs: 60,
	})

	stats := cm.GetFeedbackStats()
	if stats["total_feedback"].(int) != 2 {
		t.Errorf("expected 2 feedback, got %v", stats["total_feedback"])
	}
}
