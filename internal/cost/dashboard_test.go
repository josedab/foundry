package cost

import (
	"testing"
	"time"
)

func TestNewDashboardService(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)
	if d == nil {
		t.Fatal("expected non-nil dashboard service")
	}
	if d.Analytics() != a {
		t.Fatal("expected same analytics instance")
	}
}

func TestGetTenantSummary_Empty(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)
	period := TimePeriod{
		Start: time.Now().Add(-24 * time.Hour),
		End:   time.Now(),
	}
	summary := d.GetTenantSummary("", period)
	if summary == nil {
		t.Fatal("expected non-nil summary")
	}
	if summary.TotalCost != 0 {
		t.Fatalf("expected 0 cost, got %f", summary.TotalCost)
	}
	if summary.ExecutionCount != 0 {
		t.Fatalf("expected 0 executions, got %d", summary.ExecutionCount)
	}
}

func TestGetTenantSummary_WithRecords(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)

	now := time.Now().UTC()
	a.Ingest([]CostRecord{
		{Team: "team1", WorkflowID: "wf1", ExecutionID: "e1", CostUSD: 0.5, Model: "gpt-4o", RecordedAt: now},
		{Team: "team1", WorkflowID: "wf1", ExecutionID: "e2", CostUSD: 0.3, Model: "gpt-4o-mini", RecordedAt: now},
		{Team: "team2", WorkflowID: "wf2", ExecutionID: "e3", CostUSD: 1.0, Model: "gpt-4o", RecordedAt: now},
	})

	period := TimePeriod{Start: now.Add(-1 * time.Hour), End: now.Add(1 * time.Hour)}

	// All tenants
	summary := d.GetTenantSummary("", period)
	if summary.ExecutionCount != 3 {
		t.Fatalf("expected 3 executions, got %d", summary.ExecutionCount)
	}
	if summary.TotalCost != 1.8 {
		t.Fatalf("expected 1.8 total cost, got %f", summary.TotalCost)
	}

	// Specific tenant
	summary = d.GetTenantSummary("team1", period)
	if summary.ExecutionCount != 2 {
		t.Fatalf("expected 2 executions, got %d", summary.ExecutionCount)
	}
	if summary.TotalCost != 0.8 {
		t.Fatalf("expected 0.8 total cost, got %f", summary.TotalCost)
	}
	if len(summary.ModelBreakdown) != 2 {
		t.Fatalf("expected 2 models, got %d", len(summary.ModelBreakdown))
	}
}

func TestGetLatencyPercentiles_Empty(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)
	period := TimePeriod{Start: time.Now().Add(-1 * time.Hour), End: time.Now().Add(1 * time.Hour)}

	p := d.GetLatencyPercentiles("", period)
	if p.P50 != 0 {
		t.Fatalf("expected 0 for empty, got %f", p.P50)
	}
}

func TestGetModelUsage(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)

	now := time.Now().UTC()
	a.Ingest([]CostRecord{
		{Model: "gpt-4o", CostUSD: 0.5, RecordedAt: now},
		{Model: "gpt-4o", CostUSD: 0.3, RecordedAt: now},
		{Model: "gpt-4o-mini", CostUSD: 0.1, RecordedAt: now},
	})

	period := TimePeriod{Start: now.Add(-1 * time.Hour), End: now.Add(1 * time.Hour)}
	usage := d.GetModelUsage("", period)

	if len(usage) != 2 {
		t.Fatalf("expected 2 models, got %d", len(usage))
	}
	// Should be sorted by cost descending
	if usage[0].Model != "gpt-4o" {
		t.Fatalf("expected gpt-4o first, got %s", usage[0].Model)
	}
	if usage[0].Calls != 2 {
		t.Fatalf("expected 2 calls for gpt-4o, got %d", usage[0].Calls)
	}
}

func TestDetectAnomalies_NotEnoughData(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)

	// Less than 2 days — should return nil
	now := time.Now().UTC()
	a.Ingest([]CostRecord{{CostUSD: 100, RecordedAt: now}})
	anomalies := d.DetectAnomalies("")
	if anomalies != nil {
		t.Fatal("expected nil with insufficient data")
	}
}

func TestGetCostTrends(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)

	now := time.Now().UTC()
	a.Ingest([]CostRecord{
		{CostUSD: 1.0, RecordedAt: now},
		{CostUSD: 2.0, RecordedAt: now.Add(-24 * time.Hour)},
	})

	period := TimePeriod{Start: now.Add(-48 * time.Hour), End: now.Add(1 * time.Hour)}
	trend := d.GetCostTrends("", period, "daily")
	if trend.TotalCost != 3.0 {
		t.Fatalf("expected 3.0 total cost, got %f", trend.TotalCost)
	}
	if len(trend.DataPoints) < 1 {
		t.Fatal("expected at least 1 data point")
	}
}

func TestGetExecutionPatterns(t *testing.T) {
	a := NewAnalytics()
	d := NewDashboardService(a)

	now := time.Now().UTC()
	a.Ingest([]CostRecord{
		{CostUSD: 1.0, RecordedAt: now},
	})

	period := TimePeriod{Start: now.Add(-1 * time.Hour), End: now.Add(1 * time.Hour)}
	pattern := d.GetExecutionPatterns("", period)
	if pattern.ByHour[now.Hour()] != 1 {
		t.Fatalf("expected 1 execution at hour %d", now.Hour())
	}
}

func TestPercentile(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	p50 := percentile(values, 50)
	if p50 < 5 || p50 > 6 {
		t.Fatalf("expected p50 around 5.5, got %f", p50)
	}

	// Empty
	p := percentile(nil, 50)
	if p != 0 {
		t.Fatalf("expected 0 for empty, got %f", p)
	}
}

func TestMeanStdDev(t *testing.T) {
	mean, stddev := meanStdDev([]float64{2, 4, 4, 4, 5, 5, 7, 9})
	if mean != 5.0 {
		t.Fatalf("expected mean 5.0, got %f", mean)
	}
	if stddev < 1.9 || stddev > 2.1 {
		t.Fatalf("expected stddev ~2.0, got %f", stddev)
	}

	// Empty
	m, s := meanStdDev(nil)
	if m != 0 || s != 0 {
		t.Fatal("expected 0 for empty")
	}
}
