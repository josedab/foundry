package approval

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestReviewQueue_ListPendingReviews(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())
	ctx := context.Background()

	_ = base.Submit(ctx, &ApprovalRequest{
		ID: "r1", ExecutionID: "e1", StepID: "s1",
		Title: "Review output", CostSoFar: 0.5,
	})

	items := rq.ListPendingReviews(ctx)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].SLAStatus != "ok" {
		t.Errorf("expected ok SLA, got %s", items[0].SLAStatus)
	}
}

func TestReviewQueue_SLAStatus(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	sla := SLAConfig{
		WarningThreshold:  1 * time.Millisecond,
		CriticalThreshold: 2 * time.Millisecond,
		AutoEscalateAfter: 3 * time.Millisecond,
		AutoRejectAfter:   4 * time.Millisecond,
	}
	rq := NewReviewQueue(base, sla, slog.Default())
	ctx := context.Background()

	_ = base.Submit(ctx, &ApprovalRequest{ID: "r1", ExecutionID: "e1", StepID: "s1"})
	time.Sleep(5 * time.Millisecond)

	items := rq.ListPendingReviews(ctx)
	if len(items) == 0 {
		t.Fatal("expected pending items")
	}
}

func TestReviewQueue_EscalationChain(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())

	err := rq.AddEscalationChain(&EscalationChain{
		Name: "default",
		Steps: []EscalationStep{
			{Level: 1, Assignees: []string{"user1"}, Timeout: 30 * time.Minute},
			{Level: 2, Assignees: []string{"manager1"}, Timeout: 1 * time.Hour},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Empty chain should fail
	err = rq.AddEscalationChain(&EscalationChain{Name: "empty"})
	if err == nil {
		t.Error("expected error for empty chain")
	}
}

func TestReviewQueue_Comments(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())

	comment, err := rq.AddComment("r1", "user1", "looks good")
	if err != nil {
		t.Fatal(err)
	}
	if comment.Content != "looks good" {
		t.Errorf("expected 'looks good', got %s", comment.Content)
	}

	comments := rq.GetComments("r1")
	if len(comments) != 1 {
		t.Errorf("expected 1 comment, got %d", len(comments))
	}

	_, err = rq.AddComment("r1", "user1", "")
	if err == nil {
		t.Error("expected error for empty comment")
	}
}

func TestReviewQueue_StepHistory(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())

	rq.RecordStepHistory("e1", StepHistoryEntry{
		StepID: "s1", StepName: "classify", StepType: "inference",
		Status: "completed", CostUSD: 0.01,
	})

	ctx := context.Background()
	_ = base.Submit(ctx, &ApprovalRequest{
		ID: "r1", ExecutionID: "e1", StepID: "s2",
	})

	items := rq.ListPendingReviews(ctx)
	if len(items) == 0 {
		t.Fatal("expected items")
	}
	if len(items[0].StepHistory) != 1 {
		t.Errorf("expected 1 step history entry, got %d", len(items[0].StepHistory))
	}
}

func TestReviewQueue_QuietHours(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())

	rq.SetQuietHours(QuietHoursConfig{Enabled: false})
	if rq.IsQuietHours() {
		t.Error("expected not quiet hours when disabled")
	}
}

func TestReviewQueue_Priority(t *testing.T) {
	base := NewApprovalQueue(nil, slog.Default())
	rq := NewReviewQueue(base, DefaultSLAConfig(), slog.Default())
	ctx := context.Background()

	_ = base.Submit(ctx, &ApprovalRequest{ID: "r1", ExecutionID: "e1", StepID: "s1"})
	_ = base.Submit(ctx, &ApprovalRequest{ID: "r2", ExecutionID: "e2", StepID: "s2"})

	rq.SetPriority("r1", 10)
	rq.SetPriority("r2", 100)

	items := rq.ListPendingReviews(ctx)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Request.ID != "r2" {
		t.Errorf("expected r2 first (higher priority), got %s", items[0].Request.ID)
	}
}

func TestTeamsNotifier(t *testing.T) {
	tn := NewTeamsNotifier("", slog.Default())
	err := tn.Notify(context.Background(), &ApprovalRequest{}, "test")
	if err != nil {
		t.Errorf("expected no error for empty webhook, got %v", err)
	}
}

func TestEmailNotifier(t *testing.T) {
	en := NewEmailNotifier("", "from@test.com", slog.Default())
	err := en.Notify(context.Background(), &ApprovalRequest{}, []string{"to@test.com"}, "test")
	if err != nil {
		t.Errorf("expected no error for empty SMTP, got %v", err)
	}
}
