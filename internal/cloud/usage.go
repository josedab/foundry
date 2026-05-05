package cloud

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// UsageRecord tracks a single execution for billing.
type UsageRecord struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	WorkflowID  string    `json:"workflow_id"`
	ExecutionID string    `json:"execution_id"`
	CostUSD     float64   `json:"cost_usd"`
	DurationMs  int64     `json:"duration_ms"`
	StepCount   int       `json:"step_count"`
	Timestamp   time.Time `json:"timestamp"`
}

// Invoice represents a billing period.
type Invoice struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	TotalExecutions int      `json:"total_executions"`
	TotalCostUSD   float64   `json:"total_cost_usd"`
	AmountDueUSD   float64   `json:"amount_due_usd"`
	Status         string    `json:"status"` // pending, paid, overdue
}

// UsageSummary aggregates usage for a billing period.
type UsageSummary struct {
	TenantID           string    `json:"tenant_id"`
	PeriodStart        time.Time `json:"period_start"`
	PeriodEnd          time.Time `json:"period_end"`
	TotalExecutions    int       `json:"total_executions"`
	TotalCostUSD       float64   `json:"total_cost_usd"`
	TotalDurationMs    int64     `json:"total_duration_ms"`
	BillableExecutions int       `json:"billable_executions"`
	EstimatedBillUSD   float64   `json:"estimated_bill_usd"`
}

// RecordUsage records an execution for billing.
func (cp *ControlPlane) RecordUsage(_ context.Context, tenantID, workflowID, executionID string, costUSD float64, durationMs int64, stepCount int) error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	record := UsageRecord{
		ID:          uuid.New().String(),
		TenantID:    tenantID,
		WorkflowID:  workflowID,
		ExecutionID: executionID,
		CostUSD:     costUSD,
		DurationMs:  durationMs,
		StepCount:   stepCount,
		Timestamp:   time.Now().UTC(),
	}

	cp.usage[tenantID] = append(cp.usage[tenantID], record)
	return nil
}

// GetUsageSummary returns usage stats for a tenant in a time range.
func (cp *ControlPlane) GetUsageSummary(_ context.Context, tenantID string, from, to time.Time) (*UsageSummary, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()

	summary := &UsageSummary{
		TenantID:    tenantID,
		PeriodStart: from,
		PeriodEnd:   to,
	}

	for _, r := range cp.usage[tenantID] {
		if r.Timestamp.Before(from) || r.Timestamp.After(to) {
			continue
		}
		summary.TotalExecutions++
		summary.TotalCostUSD += r.CostUSD
		summary.TotalDurationMs += r.DurationMs
	}

	tenant, ok := cp.tenants[tenantID]
	if ok {
		limits := DefaultPlanLimits(tenant.Plan)
		billable := summary.TotalExecutions - limits.IncludedExecutions
		if billable < 0 {
			billable = 0
		}
		summary.BillableExecutions = billable
		summary.EstimatedBillUSD = float64(billable) * limits.PricePerExecution
	}

	return summary, nil
}

// CheckRateLimit validates that a tenant hasn't exceeded their plan limits.
func (cp *ControlPlane) CheckRateLimit(_ context.Context, tenantID string) error {
	cp.mu.RLock()
	defer cp.mu.RUnlock()

	tenant, ok := cp.tenants[tenantID]
	if !ok {
		return fmt.Errorf("tenant %s not found", tenantID)
	}

	limits := DefaultPlanLimits(tenant.Plan)
	if limits.MaxExecutionsPerDay < 0 {
		return nil // unlimited
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)
	todayCount := 0
	for _, r := range cp.usage[tenantID] {
		if !r.Timestamp.Before(today) {
			todayCount++
		}
	}

	if todayCount >= limits.MaxExecutionsPerDay {
		return fmt.Errorf("daily execution limit reached (%d/%d)", todayCount, limits.MaxExecutionsPerDay)
	}
	return nil
}
