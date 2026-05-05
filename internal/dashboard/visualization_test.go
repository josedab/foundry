package dashboard

import (
	"log/slog"
	"testing"
	"time"
)

func TestAlertManager_RulesAndTrigger(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	am := NewAlertManager(hub, slog.Default())

	rule := AlertRule{
		ID:        "rule-1",
		Name:      "Cost spike",
		Type:      "cost_spike",
		Threshold: 2.0,
		Severity:  AlertWarning,
		Enabled:   true,
	}
	am.AddRule(rule)

	rules := am.ListRules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}

	alert := am.TriggerAlert(&rule, 0.10, "Test alert")
	if alert.Status != AlertActive {
		t.Fatalf("expected active, got %s", alert.Status)
	}

	active := am.GetActiveAlerts()
	if len(active) != 1 {
		t.Fatalf("expected 1 active alert, got %d", len(active))
	}

	err := am.ResolveAlert(alert.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	active = am.GetActiveAlerts()
	if len(active) != 0 {
		t.Fatalf("expected 0 active alerts after resolve, got %d", len(active))
	}
}

func TestAlertManager_CheckCostSpike(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	am := NewAlertManager(hub, slog.Default())

	am.AddRule(AlertRule{
		Name:      "cost-spike-rule",
		Type:      "cost_spike",
		Threshold: 3.0,
		Severity:  AlertCritical,
		Enabled:   true,
	})

	// Normal cost - no alert
	am.CheckCostSpike("wf-1", 0.05, 0.04)
	if len(am.GetActiveAlerts()) != 0 {
		t.Fatal("should not trigger for normal cost")
	}

	// Spike - should trigger
	am.CheckCostSpike("wf-1", 0.50, 0.05)
	if len(am.GetActiveAlerts()) != 1 {
		t.Fatal("should trigger for cost spike")
	}
}

func TestAlertManager_CheckErrorRate(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	am := NewAlertManager(hub, slog.Default())

	am.AddRule(AlertRule{
		Name:      "error-rate-rule",
		Type:      "error_rate",
		Threshold: 0.1,
		Severity:  AlertWarning,
		Enabled:   true,
	})

	am.CheckErrorRate("wf-1", 0.05)
	if len(am.GetActiveAlerts()) != 0 {
		t.Fatal("should not trigger for low error rate")
	}

	am.CheckErrorRate("wf-1", 0.15)
	if len(am.GetActiveAlerts()) != 1 {
		t.Fatal("should trigger for high error rate")
	}
}

func TestVisualizationService_Latency(t *testing.T) {
	ct := NewCostTracker()
	vs := NewVisualizationService(ct)

	for i := 0; i < 20; i++ {
		vs.RecordLatency("step-1", float64(50+i))
		vs.RecordLatency("step-2", float64(100+i*2))
	}

	heatmap := vs.GetLatencyHeatmap(24)
	if len(heatmap) == 0 {
		t.Fatal("expected heatmap entries")
	}
}

func TestVisualizationService_ModelUsage(t *testing.T) {
	ct := NewCostTracker()
	vs := NewVisualizationService(ct)

	vs.RecordModelUsage("gpt-4o", "openai", 0.05, 500, 1000, false)
	vs.RecordModelUsage("gpt-4o", "openai", 0.03, 400, 800, false)
	vs.RecordModelUsage("gpt-4o-mini", "openai", 0.002, 200, 500, false)
	vs.RecordModelUsage("gpt-4o-mini", "openai", 0.001, 150, 300, true)

	usage := vs.GetModelUsage()
	if len(usage) != 2 {
		t.Fatalf("expected 2 model entries, got %d", len(usage))
	}

	// Should be sorted by cost desc, so gpt-4o first
	if usage[0].Model != "gpt-4o" {
		t.Fatalf("expected gpt-4o first, got %s", usage[0].Model)
	}
	if usage[0].Invocations != 2 {
		t.Fatalf("expected 2 invocations, got %d", usage[0].Invocations)
	}
}

func TestMonitoringHub_Broadcast(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())

	ch := hub.Subscribe("client-1")
	defer hub.Unsubscribe("client-1")

	hub.Broadcast(ExecutionEvent{
		Type:      "test",
		Timestamp: time.Now(),
		Data:      "hello",
	})

	select {
	case event := <-ch:
		if event.Type != "test" {
			t.Fatalf("expected test event, got %s", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for broadcast event")
	}
}
