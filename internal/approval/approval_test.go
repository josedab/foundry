package approval

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestApprovalQueue(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{
		ExecutionID:  "exec-1",
		WorkflowID:   "wf-1",
		StepID:       "step-review",
		Title:        "Review customer response",
		Description:  "Please review the draft response",
		Input:        json.RawMessage(`{"draft": "Hello customer..."}`),
		LLMReasoning: "Generated based on support ticket classification",
		CostSoFar:    0.05,
		AssignedTo:   []string{"alice@example.com"},
	}

	if err := q.Submit(ctx, req); err != nil {
		t.Fatal(err)
	}

	// List pending
	pending := q.ListPending(ctx)
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending, got %d", len(pending))
	}
	if pending[0].Title != "Review customer response" {
		t.Errorf("unexpected title: %s", pending[0].Title)
	}

	// Get request
	got, err := q.GetRequest(ctx, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPending {
		t.Errorf("expected pending, got %s", got.Status)
	}

	// Approve
	decision := &ApprovalDecision{
		RequestID:  req.ID,
		ReviewerID: "alice",
		Action:     ActionApprove,
		Comment:    "Looks good",
	}
	if err := q.Decide(ctx, decision); err != nil {
		t.Fatal(err)
	}

	got, _ = q.GetRequest(ctx, req.ID)
	if got.Status != StatusApproved {
		t.Errorf("expected approved, got %s", got.Status)
	}

	// Should no longer be in pending
	pending = q.ListPending(ctx)
	if len(pending) != 0 {
		t.Errorf("expected 0 pending, got %d", len(pending))
	}

	// Audit trail
	trail := q.GetAuditTrail(ctx, req.ID)
	if len(trail) != 2 {
		t.Fatalf("expected 2 audit entries, got %d", len(trail))
	}
	if trail[0].Action != "created" {
		t.Errorf("expected created, got %s", trail[0].Action)
	}
	if trail[1].Action != "approve" {
		t.Errorf("expected approve, got %s", trail[1].Action)
	}
	if trail[1].ReviewerID != "alice" {
		t.Errorf("expected alice, got %s", trail[1].ReviewerID)
	}
}

func TestReject(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{
		ExecutionID: "exec-1",
		WorkflowID:  "wf-1",
		StepID:      "step-1",
	}
	_ = q.Submit(ctx, req)

	err := q.Decide(ctx, &ApprovalDecision{
		RequestID:  req.ID,
		ReviewerID: "bob",
		Action:     ActionReject,
		Comment:    "Needs revision",
	})
	if err != nil {
		t.Fatal(err)
	}

	got, _ := q.GetRequest(ctx, req.ID)
	if got.Status != StatusRejected {
		t.Errorf("expected rejected, got %s", got.Status)
	}
}

func TestEscalate(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{
		ExecutionID: "exec-1",
		WorkflowID:  "wf-1",
		StepID:      "step-1",
	}
	_ = q.Submit(ctx, req)

	err := q.Decide(ctx, &ApprovalDecision{
		RequestID:  req.ID,
		ReviewerID: "bob",
		Action:     ActionEscalate,
		Comment:    "Need manager review",
	})
	if err != nil {
		t.Fatal(err)
	}

	got, _ := q.GetRequest(ctx, req.ID)
	if got.Status != StatusEscalated {
		t.Errorf("expected escalated, got %s", got.Status)
	}
}

func TestDoubleDecision(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1"}
	_ = q.Submit(ctx, req)
	_ = q.Decide(ctx, &ApprovalDecision{RequestID: req.ID, ReviewerID: "alice", Action: ActionApprove})

	err := q.Decide(ctx, &ApprovalDecision{RequestID: req.ID, ReviewerID: "bob", Action: ActionReject})
	if err == nil {
		t.Error("expected error for deciding on non-pending request")
	}
}

func TestMissingReviewer(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1"}
	_ = q.Submit(ctx, req)

	err := q.Decide(ctx, &ApprovalDecision{RequestID: req.ID, Action: ActionApprove})
	if err == nil {
		t.Error("expected error for missing reviewer")
	}
}

func TestExpireStale(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	past := time.Now().Add(-1 * time.Hour)
	req := &ApprovalRequest{
		ExecutionID: "exec-1",
		WorkflowID:  "wf-1",
		StepID:      "step-1",
		ExpiresAt:   &past,
	}
	_ = q.Submit(ctx, req)

	expired := q.ExpireStale(ctx)
	if expired != 1 {
		t.Errorf("expected 1 expired, got %d", expired)
	}

	got, _ := q.GetRequest(ctx, req.ID)
	if got.Status != StatusExpired {
		t.Errorf("expected expired, got %s", got.Status)
	}
}

func TestStats(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		req := &ApprovalRequest{ExecutionID: "exec", WorkflowID: "wf-1", StepID: "step-1"}
		_ = q.Submit(ctx, req)
	}

	stats := q.Stats(ctx)
	if stats["total"] != 5 {
		t.Errorf("expected 5 total, got %d", stats["total"])
	}
	if stats["pending"] != 5 {
		t.Errorf("expected 5 pending, got %d", stats["pending"])
	}
}
