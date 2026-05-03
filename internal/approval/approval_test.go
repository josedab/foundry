package approval

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

func TestStats_MixedStatuses(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	// Submit 4 requests
	reqs := make([]*ApprovalRequest, 4)
	for i := 0; i < 4; i++ {
		reqs[i] = &ApprovalRequest{ExecutionID: "exec", WorkflowID: "wf-1", StepID: "step-1"}
		_ = q.Submit(ctx, reqs[i])
	}

	// Approve first, reject second, escalate third, leave fourth pending
	_ = q.Decide(ctx, &ApprovalDecision{RequestID: reqs[0].ID, ReviewerID: "alice", Action: ActionApprove})
	_ = q.Decide(ctx, &ApprovalDecision{RequestID: reqs[1].ID, ReviewerID: "bob", Action: ActionReject})
	_ = q.Decide(ctx, &ApprovalDecision{RequestID: reqs[2].ID, ReviewerID: "carol", Action: ActionEscalate})

	stats := q.Stats(ctx)
	if stats["total"] != 4 {
		t.Errorf("expected 4 total, got %d", stats["total"])
	}
	if stats["approved"] != 1 {
		t.Errorf("expected 1 approved, got %d", stats["approved"])
	}
	if stats["rejected"] != 1 {
		t.Errorf("expected 1 rejected, got %d", stats["rejected"])
	}
	if stats["escalated"] != 1 {
		t.Errorf("expected 1 escalated, got %d", stats["escalated"])
	}
	if stats["pending"] != 1 {
		t.Errorf("expected 1 pending, got %d", stats["pending"])
	}
}

func TestDecide_EditAction(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1"}
	_ = q.Submit(ctx, req)

	err := q.Decide(ctx, &ApprovalDecision{
		RequestID:  req.ID,
		ReviewerID: "alice",
		Action:     ActionEdit,
		EditedData: json.RawMessage(`{"modified": true}`),
		Comment:    "Fixed output",
	})
	if err != nil {
		t.Fatal(err)
	}

	got, _ := q.GetRequest(ctx, req.ID)
	if got.Status != StatusEdited {
		t.Errorf("expected edited, got %s", got.Status)
	}
}

func TestDecide_InvalidAction(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	req := &ApprovalRequest{ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1"}
	_ = q.Submit(ctx, req)

	err := q.Decide(ctx, &ApprovalDecision{
		RequestID:  req.ID,
		ReviewerID: "alice",
		Action:     Action("invalid"),
	})
	if err == nil {
		t.Error("expected error for invalid action")
	}
}

func TestDecide_RequestNotFound(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	err := q.Decide(context.Background(), &ApprovalDecision{
		RequestID:  "nonexistent",
		ReviewerID: "alice",
		Action:     ActionApprove,
	})
	if err == nil {
		t.Error("expected error for missing request")
	}
}

func TestListPending_FiltersExpired(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	ctx := context.Background()

	past := time.Now().Add(-1 * time.Hour)
	future := time.Now().Add(1 * time.Hour)

	// Expired request
	_ = q.Submit(ctx, &ApprovalRequest{
		ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1",
		ExpiresAt: &past,
	})
	// Non-expired request
	_ = q.Submit(ctx, &ApprovalRequest{
		ExecutionID: "exec-2", WorkflowID: "wf-1", StepID: "step-2",
		ExpiresAt: &future,
	})
	// No expiry
	_ = q.Submit(ctx, &ApprovalRequest{
		ExecutionID: "exec-3", WorkflowID: "wf-1", StepID: "step-3",
	})

	pending := q.ListPending(ctx)
	if len(pending) != 2 {
		t.Errorf("expected 2 pending (expired filtered), got %d", len(pending))
	}
}

func TestSendSlackNotification(t *testing.T) {
	received := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := &NotificationConfig{SlackWebhookURL: server.URL}
	q := NewApprovalQueue(config, slog.Default())

	req := &ApprovalRequest{
		ID:          "req-1",
		ExecutionID: "exec-1",
		StepID:      "step-1",
		CostSoFar:   0.05,
	}
	q.sendSlackNotification(context.Background(), req, "new_request")

	select {
	case <-received:
		// Success
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for slack notification")
	}
}

func TestSendWebhookNotification(t *testing.T) {
	received := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := &NotificationConfig{WebhookURL: server.URL}
	q := NewApprovalQueue(config, slog.Default())

	req := &ApprovalRequest{
		ID:          "req-1",
		ExecutionID: "exec-1",
		StepID:      "step-1",
		Status:      StatusPending,
	}
	q.sendWebhookNotification(context.Background(), req, "approve")

	select {
	case <-received:
		// Success
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for webhook notification")
	}
}

func TestSendSlackNotification_Emojis(t *testing.T) {
	var lastBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := &NotificationConfig{SlackWebhookURL: server.URL}
	q := NewApprovalQueue(config, slog.Default())

	req := &ApprovalRequest{ID: "r1", ExecutionID: "e1", StepID: "s1"}

	events := []string{"approve", "reject", "escalate", "new_request"}
	for _, evt := range events {
		q.sendSlackNotification(context.Background(), req, evt)
	}

	// Just verify it didn't panic and the last call made it
	if lastBody == "" {
		t.Error("expected non-empty body")
	}
}

func TestSubmit_WithNotificationConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	config := &NotificationConfig{
		SlackWebhookURL: server.URL,
		WebhookURL:      server.URL,
	}
	q := NewApprovalQueue(config, slog.Default())

	req := &ApprovalRequest{ExecutionID: "exec-1", WorkflowID: "wf-1", StepID: "step-1"}
	err := q.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// Allow goroutines to complete notifications
	time.Sleep(100 * time.Millisecond)
}

func TestGetRequest_NotFound(t *testing.T) {
	q := NewApprovalQueue(nil, slog.Default())
	_, err := q.GetRequest(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing request")
	}
}
