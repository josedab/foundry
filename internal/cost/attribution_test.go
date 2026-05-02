package cost

import (
	"math"
	"testing"
	"time"
)

func TestAttributionRecordAndReport(t *testing.T) {
	t.Parallel()
	a := NewAttribution()

	now := time.Now().UTC()
	records := []CostRecord{
		{ExecutionID: "e1", WorkflowID: "wf1", StepID: "s1", Team: "ml-team", Project: "chatbot", Namespace: "prod", CostUSD: 0.50, Provider: "openai", RecordedAt: now},
		{ExecutionID: "e1", WorkflowID: "wf1", StepID: "s2", Team: "ml-team", Project: "chatbot", Namespace: "prod", CostUSD: 0.30, Provider: "openai", RecordedAt: now},
		{ExecutionID: "e2", WorkflowID: "wf2", StepID: "s1", Team: "platform", Project: "data-pipeline", Namespace: "prod", CostUSD: 1.00, Provider: "anthropic", RecordedAt: now},
		{ExecutionID: "e3", WorkflowID: "wf1", StepID: "s1", Team: "ml-team", Project: "chatbot", Namespace: "staging", CostUSD: 0.20, Provider: "openai", RecordedAt: now},
	}
	for _, r := range records {
		if err := a.Record(r); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	report := a.GenerateReport(now.Add(-time.Hour), now.Add(time.Hour))

	if math.Abs(report.TotalCost-2.0) > 0.001 {
		t.Fatalf("expected total 2.0, got %f", report.TotalCost)
	}

	if math.Abs(report.ByTeam["ml-team"]-1.0) > 0.001 {
		t.Fatalf("expected ml-team 1.0, got %f", report.ByTeam["ml-team"])
	}
	if math.Abs(report.ByTeam["platform"]-1.0) > 0.001 {
		t.Fatalf("expected platform 1.0, got %f", report.ByTeam["platform"])
	}

	if math.Abs(report.ByProvider["openai"]-1.0) > 0.001 {
		t.Fatalf("expected openai 1.0, got %f", report.ByProvider["openai"])
	}
	if math.Abs(report.ByProvider["anthropic"]-1.0) > 0.001 {
		t.Fatalf("expected anthropic 1.0, got %f", report.ByProvider["anthropic"])
	}

	if len(report.TopWorkflows) != 2 {
		t.Fatalf("expected 2 workflows, got %d", len(report.TopWorkflows))
	}
	// wf1 has 2 executions totaling $1.00
	if report.TopWorkflows[0].WorkflowID != "wf1" && report.TopWorkflows[1].WorkflowID != "wf1" {
		t.Fatal("expected wf1 in top workflows")
	}
}

func TestAttributionTimeRange(t *testing.T) {
	t.Parallel()
	a := NewAttribution()

	past := time.Now().UTC().Add(-48 * time.Hour)
	recent := time.Now().UTC()

	a.Record(CostRecord{ExecutionID: "e1", Team: "old", CostUSD: 1.0, RecordedAt: past})
	a.Record(CostRecord{ExecutionID: "e2", Team: "new", CostUSD: 2.0, RecordedAt: recent})

	// Only last 24h
	report := a.GenerateReport(time.Now().Add(-24*time.Hour), time.Now().Add(time.Hour))
	if math.Abs(report.TotalCost-2.0) > 0.001 {
		t.Fatalf("expected 2.0 in range, got %f", report.TotalCost)
	}
}

func TestTeamAndProjectCost(t *testing.T) {
	t.Parallel()
	a := NewAttribution()
	now := time.Now().UTC()

	a.Record(CostRecord{ExecutionID: "e1", Team: "alpha", Project: "proj-a", CostUSD: 1.5, RecordedAt: now})
	a.Record(CostRecord{ExecutionID: "e2", Team: "alpha", Project: "proj-b", CostUSD: 0.5, RecordedAt: now})
	a.Record(CostRecord{ExecutionID: "e3", Team: "beta", Project: "proj-a", CostUSD: 2.0, RecordedAt: now})

	start := now.Add(-time.Hour)
	end := now.Add(time.Hour)

	teamCost := a.TeamCost("alpha", start, end)
	if math.Abs(teamCost-2.0) > 0.001 {
		t.Fatalf("expected alpha team 2.0, got %f", teamCost)
	}

	projCost := a.ProjectCost("proj-a", start, end)
	if math.Abs(projCost-3.5) > 0.001 {
		t.Fatalf("expected proj-a 3.5, got %f", projCost)
	}
}

func TestAttributionValidation(t *testing.T) {
	t.Parallel()
	a := NewAttribution()

	if err := a.Record(CostRecord{CostUSD: 1.0}); err == nil {
		t.Fatal("expected error for empty execution_id")
	}
	if err := a.Record(CostRecord{ExecutionID: "e1", CostUSD: -1.0}); err == nil {
		t.Fatal("expected error for negative cost")
	}
}

func TestNamespaceCost(t *testing.T) {
	t.Parallel()
	a := NewAttribution()
	now := time.Now().UTC()

	a.Record(CostRecord{ExecutionID: "e1", Namespace: "prod", CostUSD: 3.0, RecordedAt: now})
	a.Record(CostRecord{ExecutionID: "e2", Namespace: "staging", CostUSD: 1.0, RecordedAt: now})

	report := a.GenerateReport(now.Add(-time.Hour), now.Add(time.Hour))
	if math.Abs(report.ByNamespace["prod"]-3.0) > 0.001 {
		t.Fatalf("expected prod 3.0, got %f", report.ByNamespace["prod"])
	}
}
