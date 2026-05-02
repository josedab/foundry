package audit

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestLogAndQuery(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	l.Log(ctx, Event{
		Type:       EventWorkflowCreated,
		Action:     "create",
		Actor:      "admin",
		Namespace:  "prod",
		ResourceID: "wf-1",
	})
	l.Log(ctx, Event{
		Type:       EventExecutionStarted,
		Action:     "start",
		Actor:      "admin",
		Namespace:  "prod",
		ResourceID: "exec-1",
	})

	events := l.Query(ctx, QueryFilter{Limit: 10})
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
}

func TestQueryFilters(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	l.Log(ctx, Event{Type: EventWorkflowCreated, Action: "create", Namespace: "prod"})
	l.Log(ctx, Event{Type: EventExecutionStarted, Action: "start", Namespace: "staging"})
	l.Log(ctx, Event{Type: EventExecutionFailed, Action: "fail", Namespace: "prod", Severity: SeverityCritical})

	// Filter by namespace
	events := l.Query(ctx, QueryFilter{Namespace: "prod"})
	if len(events) != 2 {
		t.Fatalf("expected 2 prod events, got %d", len(events))
	}

	// Filter by type
	events = l.Query(ctx, QueryFilter{Types: []EventType{EventExecutionStarted}})
	if len(events) != 1 {
		t.Fatalf("expected 1 execution event, got %d", len(events))
	}

	// Filter by severity
	events = l.Query(ctx, QueryFilter{Severity: SeverityCritical})
	if len(events) != 1 {
		t.Fatalf("expected 1 critical event, got %d", len(events))
	}
}

func TestComplianceRule(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	var triggered atomic.Int32
	rule := &ComplianceRule{
		Name:       "high-cost-alert",
		EventTypes: []EventType{EventStepCompleted},
		Condition: func(e Event) bool {
			return e.CostUSD > 1.0
		},
		Action: func(e Event) {
			triggered.Add(1)
		},
		Enabled: true,
	}
	l.AddRule(rule)

	// Low cost — no violation
	l.Log(ctx, Event{Type: EventStepCompleted, Action: "complete", CostUSD: 0.5})
	// High cost — violation
	l.Log(ctx, Event{Type: EventStepCompleted, Action: "complete", CostUSD: 5.0})

	if triggered.Load() != 1 {
		t.Fatalf("expected 1 trigger, got %d", triggered.Load())
	}

	violations := l.ListViolations(10)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d", len(violations))
	}
	if violations[0].RuleName != "high-cost-alert" {
		t.Fatalf("unexpected rule name: %s", violations[0].RuleName)
	}
}

func TestDisabledRule(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	rule := &ComplianceRule{
		Name:       "disabled-rule",
		EventTypes: []EventType{EventStepCompleted},
		Condition:  func(e Event) bool { return true },
		Enabled:    false,
	}
	l.AddRule(rule)

	l.Log(ctx, Event{Type: EventStepCompleted, Action: "complete"})
	if len(l.ListViolations(10)) != 0 {
		t.Fatal("disabled rule should not trigger")
	}
}

func TestSubscription(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	ch := l.Subscribe()
	defer l.Unsubscribe(ch)

	l.Log(ctx, Event{Type: EventWorkflowCreated, Action: "create"})

	select {
	case event := <-ch:
		if event.Type != EventWorkflowCreated {
			t.Fatalf("unexpected event type: %s", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

func TestValidation(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	if err := l.Log(ctx, Event{Action: "test"}); err == nil {
		t.Fatal("expected error for missing type")
	}
	if err := l.Log(ctx, Event{Type: EventAPIRequest}); err == nil {
		t.Fatal("expected error for missing action")
	}
}

func TestExportJSON(t *testing.T) {
	l := NewLogger(slog.Default())
	ctx := context.Background()

	l.Log(ctx, Event{Type: EventWorkflowCreated, Action: "create"})
	data, err := l.ExportJSON()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(data) < 10 {
		t.Fatal("export seems too small")
	}
}

func TestEventEviction(t *testing.T) {
	l := NewLogger(slog.Default())
	l.maxEvents = 5
	ctx := context.Background()

	for i := 0; i < 10; i++ {
		l.Log(ctx, Event{Type: EventAPIRequest, Action: "request"})
	}

	if l.EventCount() != 5 {
		t.Fatalf("expected 5, got %d", l.EventCount())
	}
}
