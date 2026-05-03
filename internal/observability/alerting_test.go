package observability

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestAlertManager_AddRuleAndEvaluate(t *testing.T) {
	am := NewAlertManager(slog.Default())

	err := am.AddRule(&AlertRule{
		Name:      "high_error_rate",
		Metric:    "error_rate",
		Condition: "gt",
		Threshold: 0.5,
		Severity:  "critical",
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	rules := am.ListRules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}

	am.RecordMetric(MetricSnapshot{Metric: "error_rate", Value: 0.8})
	alerts := am.Evaluate(context.Background())
	if len(alerts) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(alerts))
	}
	if alerts[0].Severity != "critical" {
		t.Errorf("expected critical, got %s", alerts[0].Severity)
	}
}

func TestAlertManager_NoBelowThreshold(t *testing.T) {
	am := NewAlertManager(slog.Default())
	_ = am.AddRule(&AlertRule{
		Name: "high_cost", Metric: "cost_usd", Condition: "gt",
		Threshold: 100, Severity: "warning", Enabled: true,
	})

	am.RecordMetric(MetricSnapshot{Metric: "cost_usd", Value: 50})
	alerts := am.Evaluate(context.Background())
	if len(alerts) != 0 {
		t.Errorf("expected 0 alerts, got %d", len(alerts))
	}
}

func TestAlertManager_Cooldown(t *testing.T) {
	am := NewAlertManager(slog.Default())
	_ = am.AddRule(&AlertRule{
		Name: "test", Metric: "x", Condition: "gt",
		Threshold: 0, Severity: "info", Enabled: true,
		Cooldown: 1 * time.Hour,
	})

	am.RecordMetric(MetricSnapshot{Metric: "x", Value: 1})
	alerts1 := am.Evaluate(context.Background())
	alerts2 := am.Evaluate(context.Background())

	if len(alerts1) != 1 {
		t.Error("expected first eval to fire")
	}
	if len(alerts2) != 0 {
		t.Error("expected second eval suppressed by cooldown")
	}
}

func TestAlertManager_DisabledRule(t *testing.T) {
	am := NewAlertManager(slog.Default())
	_ = am.AddRule(&AlertRule{
		Name: "disabled", Metric: "x", Condition: "gt",
		Threshold: 0, Enabled: false,
	})
	am.RecordMetric(MetricSnapshot{Metric: "x", Value: 1})
	alerts := am.Evaluate(context.Background())
	if len(alerts) != 0 {
		t.Error("expected no alerts for disabled rule")
	}
}

func TestAlertManager_GetAlerts(t *testing.T) {
	am := NewAlertManager(slog.Default())
	_ = am.AddRule(&AlertRule{
		Name: "test", Metric: "x", Condition: "gt",
		Threshold: 0, Severity: "info", Enabled: true,
	})
	am.RecordMetric(MetricSnapshot{Metric: "x", Value: 1})
	am.Evaluate(context.Background())

	alerts := am.GetAlerts(10)
	if len(alerts) != 1 {
		t.Errorf("expected 1 alert, got %d", len(alerts))
	}
}

func TestAlertManager_RemoveRule(t *testing.T) {
	am := NewAlertManager(slog.Default())
	_ = am.AddRule(&AlertRule{ID: "r1", Name: "test", Metric: "x", Enabled: true})
	am.RemoveRule("r1")
	rules := am.ListRules()
	if len(rules) != 0 {
		t.Errorf("expected 0 rules, got %d", len(rules))
	}
}

func TestAlertManager_ValidationError(t *testing.T) {
	am := NewAlertManager(slog.Default())
	err := am.AddRule(&AlertRule{})
	if err == nil {
		t.Error("expected error for empty rule name")
	}
}

func TestSLATracker(t *testing.T) {
	st := NewSLATracker(slog.Default())
	_ = st.AddTarget(&SLATarget{
		Name:        "availability",
		Metric:      "availability",
		TargetValue: 99.9,
	})

	targets := st.GetTargets()
	if len(targets) != 1 {
		t.Fatalf("expected 1 target, got %d", len(targets))
	}

	st.RecordMetric(targets[0].ID, 99.95)
	if !targets[0].Compliant {
		t.Error("expected compliant")
	}

	st.RecordMetric(targets[0].ID, 99.5)
	if targets[0].Compliant {
		t.Error("expected non-compliant")
	}
}

func TestSLATracker_ErrorRate(t *testing.T) {
	st := NewSLATracker(slog.Default())
	_ = st.AddTarget(&SLATarget{
		Name: "error_rate", Metric: "error_rate", TargetValue: 0.01,
	})
	targets := st.GetTargets()
	st.RecordMetric(targets[0].ID, 0.005)
	if !targets[0].Compliant {
		t.Error("expected compliant for low error rate")
	}
}

func TestMetricsAggregator(t *testing.T) {
	ma := NewMetricsAggregator()
	now := time.Now()
	ma.Record("latency", 100, now)
	ma.Record("latency", 200, now)

	avgs := ma.GetHourlyAvg("latency")
	if len(avgs) == 0 {
		t.Fatal("expected hourly averages")
	}
	for _, avg := range avgs {
		if avg != 150 {
			t.Errorf("expected 150, got %f", avg)
		}
	}
}

func TestConditions(t *testing.T) {
	am := NewAlertManager(slog.Default())
	tests := []struct {
		value     float64
		condition string
		threshold float64
		want      bool
	}{
		{10, "gt", 5, true},
		{5, "gt", 10, false},
		{10, "gte", 10, true},
		{5, "lt", 10, true},
		{10, "lte", 10, true},
		{10, "eq", 10, true},
		{10, "eq", 5, false},
	}
	for _, tt := range tests {
		got := am.checkCondition(tt.value, tt.condition, tt.threshold)
		if got != tt.want {
			t.Errorf("checkCondition(%f, %s, %f) = %v, want %v", tt.value, tt.condition, tt.threshold, got, tt.want)
		}
	}
}
