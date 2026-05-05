package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestTriggerManager_RegisterAndList(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	trigger, err := tm.RegisterTrigger(TriggerConfig{
		Source:     TriggerWebhook,
		WorkflowID: "wf-123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if trigger.ID == "" {
		t.Fatal("expected non-empty trigger ID")
	}

	triggers := tm.ListTriggers()
	if len(triggers) != 1 {
		t.Fatalf("expected 1 trigger, got %d", len(triggers))
	}
}

func TestTriggerManager_RegisterRequiresWorkflow(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	_, err := tm.RegisterTrigger(TriggerConfig{
		Source: TriggerWebhook,
	})
	if err == nil {
		t.Fatal("expected error for missing workflow_id")
	}
}

func TestTriggerManager_Remove(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	trigger, _ := tm.RegisterTrigger(TriggerConfig{
		Source:     TriggerWebhook,
		WorkflowID: "wf-123",
	})

	if err := tm.RemoveTrigger(trigger.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tm.ListTriggers()) != 0 {
		t.Fatal("expected 0 triggers after removal")
	}

	if err := tm.RemoveTrigger("nonexistent"); err == nil {
		t.Fatal("expected error for nonexistent trigger")
	}
}

func TestTriggerManager_ProcessEvent(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	var executedWorkflow string
	tm.SetExecutionCallback(func(_ context.Context, workflowID string, input json.RawMessage) error {
		executedWorkflow = workflowID
		return nil
	})

	tm.RegisterTrigger(TriggerConfig{
		Source:     TriggerWebhook,
		WorkflowID: "wf-123",
	})

	evt, err := tm.ProcessEvent("webhook", json.RawMessage(`{"event":"push"}`), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if evt == nil {
		t.Fatal("expected non-nil trigger event")
	}
	if executedWorkflow != "wf-123" {
		t.Fatalf("expected wf-123, got %s", executedWorkflow)
	}
}

func TestTriggerManager_ProcessEvent_NoMatch(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	tm.RegisterTrigger(TriggerConfig{
		Source:     TriggerWebhook,
		WorkflowID: "wf-123",
	})

	_, err := tm.ProcessEvent("queue", json.RawMessage(`{}`), nil)
	if err == nil {
		t.Fatal("expected error for non-matching source")
	}
}

func TestTriggerManager_Stats(t *testing.T) {
	tm := NewTriggerManager(slog.Default())

	tm.SetExecutionCallback(func(context.Context, string, json.RawMessage) error { return nil })

	tm.RegisterTrigger(TriggerConfig{
		Source:     TriggerWebhook,
		WorkflowID: "wf-123",
	})

	tm.ProcessEvent("webhook", json.RawMessage(`{}`), nil)
	tm.ProcessEvent("webhook", json.RawMessage(`{}`), nil)

	stats := tm.GetStats()
	if stats.TotalEvents < 2 {
		t.Fatalf("expected at least 2 events, got %d", stats.TotalEvents)
	}
}
