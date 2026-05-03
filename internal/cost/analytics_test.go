package cost

import (
	"testing"
	"time"
)

func TestAnalytics_Breakdown(t *testing.T) {
	analytics := NewAnalytics()

	now := time.Now().UTC()
	records := []CostRecord{
		{ExecutionID: "e1", WorkflowID: "wf1", StepID: "s1", Team: "team-a", Model: "gpt-4o", Provider: "openai", CostUSD: 0.05, RecordedAt: now},
		{ExecutionID: "e1", WorkflowID: "wf1", StepID: "s2", Team: "team-a", Model: "gpt-4o-mini", Provider: "openai", CostUSD: 0.01, RecordedAt: now},
		{ExecutionID: "e2", WorkflowID: "wf2", StepID: "s1", Team: "team-b", Model: "claude-sonnet-4-20250514", Provider: "anthropic", CostUSD: 0.08, RecordedAt: now},
	}
	analytics.Ingest(records)

	period := TimePeriod{Start: now.Add(-time.Hour), End: now.Add(time.Hour)}
	bd := analytics.GetBreakdown(period)

	if abs(bd.TotalCost-0.14) > 0.001 {
		t.Errorf("expected total ~0.14, got %f", bd.TotalCost)
	}
	if abs(bd.ByTeam["team-a"]-0.06) > 0.001 {
		t.Errorf("expected team-a cost ~0.06, got %f", bd.ByTeam["team-a"])
	}
	if abs(bd.ByProvider["openai"]-0.06) > 0.001 {
		t.Errorf("expected openai cost ~0.06, got %f", bd.ByProvider["openai"])
	}
	if len(bd.TopSteps) != 3 {
		t.Errorf("expected 3 top steps, got %d", len(bd.TopSteps))
	}
}

func TestAnalytics_Forecast(t *testing.T) {
	analytics := NewAnalytics()

	now := time.Now().UTC()
	// Simulate 30 days of spending
	for i := 0; i < 30; i++ {
		records := []CostRecord{
			{ExecutionID: "e1", Team: "team-a", CostUSD: 10.0, RecordedAt: now.AddDate(0, 0, -i)},
		}
		analytics.Ingest(records)
	}

	forecast := analytics.GetForecast("team-a")

	if forecast.BurnRate <= 0 {
		t.Errorf("expected positive burn rate, got %f", forecast.BurnRate)
	}
	if forecast.ProjectedMonthly <= 0 {
		t.Errorf("expected positive monthly projection, got %f", forecast.ProjectedMonthly)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func TestAnalytics_BudgetAlerts(t *testing.T) {
	analytics := NewAnalytics()

	now := time.Now().UTC()
	analytics.SetBudget(&Budget{
		Owner:        "team-a",
		MonthlyLimit: 100.0,
		AlertAt:      []float64{0.80, 0.95},
		PeriodStart:  now.AddDate(0, -1, 0),
	})

	// Add records totaling $85 (85% of budget)
	for i := 0; i < 85; i++ {
		analytics.Ingest([]CostRecord{
			{ExecutionID: "e1", Team: "team-a", CostUSD: 1.0, RecordedAt: now},
		})
	}

	alerts := analytics.CheckBudgets()
	if len(alerts) == 0 {
		t.Fatal("expected budget alert")
	}
	if alerts[0].Type != "budget_warning" {
		t.Errorf("expected budget_warning, got %s", alerts[0].Type)
	}
}
