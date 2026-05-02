package cost

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// Attribution tracks cost allocation per team, project, and workflow
// for chargeback reporting.
type Attribution struct {
	mu      sync.RWMutex
	records []CostRecord
}

// CostRecord is a single cost entry attributed to an owner.
type CostRecord struct {
	ExecutionID string    `json:"execution_id"`
	WorkflowID  string    `json:"workflow_id"`
	StepID      string    `json:"step_id"`
	Team        string    `json:"team"`
	Project     string    `json:"project"`
	Namespace   string    `json:"namespace"`
	CostUSD     float64   `json:"cost_usd"`
	Provider    string    `json:"provider,omitempty"`
	Model       string    `json:"model,omitempty"`
	RecordedAt  time.Time `json:"recorded_at"`
}

// ChargebackReport aggregates costs for a reporting period.
type ChargebackReport struct {
	StartDate    time.Time              `json:"start_date"`
	EndDate      time.Time              `json:"end_date"`
	TotalCost    float64                `json:"total_cost"`
	ByTeam       map[string]float64     `json:"by_team"`
	ByProject    map[string]float64     `json:"by_project"`
	ByWorkflow   map[string]float64     `json:"by_workflow"`
	ByProvider   map[string]float64     `json:"by_provider"`
	ByNamespace  map[string]float64     `json:"by_namespace"`
	TopWorkflows []WorkflowCostSummary  `json:"top_workflows"`
}

// WorkflowCostSummary summarizes cost for a single workflow.
type WorkflowCostSummary struct {
	WorkflowID string  `json:"workflow_id"`
	TotalCost  float64 `json:"total_cost"`
	Executions int     `json:"executions"`
	AvgCost    float64 `json:"avg_cost"`
}

// NewAttribution creates a new cost attribution tracker.
func NewAttribution() *Attribution {
	return &Attribution{}
}

// Record adds a cost record for attribution.
func (a *Attribution) Record(record CostRecord) error {
	if record.ExecutionID == "" {
		return fmt.Errorf("execution_id is required")
	}
	if record.CostUSD < 0 {
		return fmt.Errorf("cost must be non-negative")
	}
	if record.RecordedAt.IsZero() {
		record.RecordedAt = time.Now().UTC()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.records = append(a.records, record)
	return nil
}

// GenerateReport creates a chargeback report for the specified time range.
func (a *Attribution) GenerateReport(startDate, endDate time.Time) *ChargebackReport {
	a.mu.RLock()
	defer a.mu.RUnlock()

	report := &ChargebackReport{
		StartDate:   startDate,
		EndDate:     endDate,
		ByTeam:      make(map[string]float64),
		ByProject:   make(map[string]float64),
		ByWorkflow:  make(map[string]float64),
		ByProvider:  make(map[string]float64),
		ByNamespace: make(map[string]float64),
	}

	workflowExecs := make(map[string]map[string]bool) // workflow → set of executions

	for _, r := range a.records {
		if r.RecordedAt.Before(startDate) || r.RecordedAt.After(endDate) {
			continue
		}

		report.TotalCost += r.CostUSD

		if r.Team != "" {
			report.ByTeam[r.Team] += r.CostUSD
		}
		if r.Project != "" {
			report.ByProject[r.Project] += r.CostUSD
		}
		if r.WorkflowID != "" {
			report.ByWorkflow[r.WorkflowID] += r.CostUSD
			if workflowExecs[r.WorkflowID] == nil {
				workflowExecs[r.WorkflowID] = make(map[string]bool)
			}
			workflowExecs[r.WorkflowID][r.ExecutionID] = true
		}
		if r.Provider != "" {
			report.ByProvider[r.Provider] += r.CostUSD
		}
		if r.Namespace != "" {
			report.ByNamespace[r.Namespace] += r.CostUSD
		}
	}

	// Build top workflows
	for wfID, cost := range report.ByWorkflow {
		execCount := len(workflowExecs[wfID])
		avgCost := 0.0
		if execCount > 0 {
			avgCost = cost / float64(execCount)
		}
		report.TopWorkflows = append(report.TopWorkflows, WorkflowCostSummary{
			WorkflowID: wfID,
			TotalCost:  cost,
			Executions: execCount,
			AvgCost:    avgCost,
		})
	}

	// Sort by cost descending
	sort.Slice(report.TopWorkflows, func(i, j int) bool {
		return report.TopWorkflows[i].TotalCost > report.TopWorkflows[j].TotalCost
	})
	if len(report.TopWorkflows) > 10 {
		report.TopWorkflows = report.TopWorkflows[:10]
	}

	return report
}

// TeamCost returns total cost for a specific team in a time range.
func (a *Attribution) TeamCost(team string, startDate, endDate time.Time) float64 {
	a.mu.RLock()
	defer a.mu.RUnlock()

	total := 0.0
	for _, r := range a.records {
		if r.Team == team && !r.RecordedAt.Before(startDate) && !r.RecordedAt.After(endDate) {
			total += r.CostUSD
		}
	}
	return total
}

// ProjectCost returns total cost for a specific project in a time range.
func (a *Attribution) ProjectCost(project string, startDate, endDate time.Time) float64 {
	a.mu.RLock()
	defer a.mu.RUnlock()

	total := 0.0
	for _, r := range a.records {
		if r.Project == project && !r.RecordedAt.Before(startDate) && !r.RecordedAt.After(endDate) {
			total += r.CostUSD
		}
	}
	return total
}

// RecordCount returns the total number of cost records.
func (a *Attribution) RecordCount() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.records)
}
