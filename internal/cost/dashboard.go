package cost

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// DashboardService provides multi-tenant analytics dashboard aggregation.
type DashboardService struct {
	analytics *Analytics
}

// NewDashboardService creates a new dashboard service wrapping an Analytics engine.
func NewDashboardService(analytics *Analytics) *DashboardService {
	return &DashboardService{analytics: analytics}
}

// TenantSummary provides a high-level overview of a tenant's usage.
type TenantSummary struct {
	TotalCost      float64               `json:"total_cost"`
	ExecutionCount int                    `json:"execution_count"`
	AvgCostUSD     float64               `json:"avg_cost_usd"`
	ModelBreakdown map[string]float64     `json:"model_breakdown"`
	TopWorkflows   []WorkflowCostSummary  `json:"top_workflows"`
	ActiveAlerts   []Alert                `json:"active_alerts"`
}

// LatencyPercentiles holds computed cost-per-record distribution.
// Because CostRecord does not carry a latency field, these percentiles
// are computed over per-record cost values (USD) and can be used as a
// proxy for relative execution cost distribution.
type LatencyPercentiles struct {
	P50 float64 `json:"p50"`
	P75 float64 `json:"p75"`
	P90 float64 `json:"p90"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
}

// ModelUsageBreakdown provides per-model usage statistics.
type ModelUsageBreakdown struct {
	Model      string  `json:"model"`
	Calls      int     `json:"calls"`
	TotalCost  float64 `json:"total_cost"`
	AvgCostUSD float64 `json:"avg_cost_usd"`
	Tokens     int64   `json:"tokens"`
}

// CostTrend holds time-series cost data points.
type CostTrend struct {
	DataPoints  []CostDataPoint `json:"data_points"`
	TotalCost   float64         `json:"total_cost"`
	Granularity string          `json:"granularity"`
}

// CostDataPoint is a single data point in a cost trend.
type CostDataPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Cost      float64   `json:"cost"`
	Count     int       `json:"count"`
}

// ExecutionPattern tracks execution patterns by hour-of-day and day-of-week.
type ExecutionPattern struct {
	ByHour      [24]int `json:"by_hour"`
	ByDayOfWeek [7]int  `json:"by_day_of_week"`
}

// AnomalyDetection holds anomaly detection configuration thresholds.
type AnomalyDetection struct {
	StdDevThreshold float64
}

// GetTenantSummary returns a high-level usage summary for a tenant.
func (d *DashboardService) GetTenantSummary(tenant string, period TimePeriod) *TenantSummary {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	summary := &TenantSummary{
		ModelBreakdown: make(map[string]float64),
	}

	workflowCosts := make(map[string]float64)
	workflowExecs := make(map[string]map[string]bool)
	var costValues []float64

	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}

		summary.TotalCost += r.CostUSD
		summary.ExecutionCount++
		costValues = append(costValues, r.CostUSD)

		if r.Model != "" {
			summary.ModelBreakdown[r.Model] += r.CostUSD
		}
		if r.WorkflowID != "" {
			workflowCosts[r.WorkflowID] += r.CostUSD
			if workflowExecs[r.WorkflowID] == nil {
				workflowExecs[r.WorkflowID] = make(map[string]bool)
			}
			workflowExecs[r.WorkflowID][r.ExecutionID] = true
		}
	}

	if len(costValues) > 0 {
		var total float64
		for _, v := range costValues {
			total += v
		}
		summary.AvgCostUSD = total / float64(len(costValues))
	}

	// Build top workflows
	for wfID, cost := range workflowCosts {
		execCount := len(workflowExecs[wfID])
		avgCost := 0.0
		if execCount > 0 {
			avgCost = cost / float64(execCount)
		}
		summary.TopWorkflows = append(summary.TopWorkflows, WorkflowCostSummary{
			WorkflowID: wfID,
			TotalCost:  cost,
			Executions: execCount,
			AvgCost:    avgCost,
		})
	}
	sort.Slice(summary.TopWorkflows, func(i, j int) bool {
		return summary.TopWorkflows[i].TotalCost > summary.TopWorkflows[j].TotalCost
	})
	if len(summary.TopWorkflows) > 10 {
		summary.TopWorkflows = summary.TopWorkflows[:10]
	}

	// Active alerts for this tenant
	for _, a := range d.analytics.alerts {
		if a.Owner == tenant {
			summary.ActiveAlerts = append(summary.ActiveAlerts, a)
		}
	}

	return summary
}

// GetLatencyPercentiles computes cost-per-record percentiles for a tenant.
func (d *DashboardService) GetLatencyPercentiles(tenant string, period TimePeriod) *LatencyPercentiles {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	var values []float64
	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}
		values = append(values, r.CostUSD)
	}

	if len(values) == 0 {
		return &LatencyPercentiles{}
	}

	sort.Float64s(values)
	return &LatencyPercentiles{
		P50: percentile(values, 50),
		P75: percentile(values, 75),
		P90: percentile(values, 90),
		P95: percentile(values, 95),
		P99: percentile(values, 99),
	}
}

// GetModelUsage returns per-model usage statistics for a tenant.
func (d *DashboardService) GetModelUsage(tenant string, period TimePeriod) []ModelUsageBreakdown {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	type modelStats struct {
		calls int
		cost  float64
	}
	stats := make(map[string]*modelStats)

	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}
		if r.Model == "" {
			continue
		}
		s, ok := stats[r.Model]
		if !ok {
			s = &modelStats{}
			stats[r.Model] = s
		}
		s.calls++
		s.cost += r.CostUSD
	}

	var result []ModelUsageBreakdown
	for model, s := range stats {
		avgCost := 0.0
		if s.calls > 0 {
			avgCost = s.cost / float64(s.calls)
		}
		result = append(result, ModelUsageBreakdown{
			Model:      model,
			Calls:      s.calls,
			TotalCost:  s.cost,
			AvgCostUSD: avgCost,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].TotalCost > result[j].TotalCost
	})
	return result
}

// DetectAnomalies detects cost spikes (>2 stddev from mean) for a tenant.
func (d *DashboardService) DetectAnomalies(tenant string) []Alert {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	now := time.Now().UTC()
	sevenDaysAgo := now.AddDate(0, 0, -7)

	// Collect daily costs over the last 7 days
	dailyCosts := make(map[string]float64)
	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(sevenDaysAgo) || r.RecordedAt.After(now) {
			continue
		}
		day := r.RecordedAt.Format("2006-01-02")
		dailyCosts[day] += r.CostUSD
	}

	if len(dailyCosts) < 2 {
		return nil
	}

	// Calculate mean and stddev
	var values []float64
	for _, v := range dailyCosts {
		values = append(values, v)
	}
	mean, stddev := meanStdDev(values)

	var alerts []Alert
	for day, cost := range dailyCosts {
		if stddev > 0 && (cost-mean) > 2*stddev {
			alerts = append(alerts, Alert{
				Type:      "anomaly",
				Owner:     tenant,
				Message:   "Cost spike detected on " + day + ": cost $" + formatFloat(cost) + " exceeds 2σ threshold $" + formatFloat(mean+2*stddev),
				Value:     cost,
				Threshold: mean + 2*stddev,
				Timestamp: now,
			})
		}
	}
	return alerts
}

// GetCostTrends returns time-series cost data with the specified granularity.
func (d *DashboardService) GetCostTrends(tenant string, period TimePeriod, granularity string) *CostTrend {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	buckets := make(map[string]*CostDataPoint)

	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}

		key := bucketKey(r.RecordedAt, granularity)
		bp, ok := buckets[key]
		if !ok {
			bp = &CostDataPoint{Timestamp: bucketTime(r.RecordedAt, granularity)}
			buckets[key] = bp
		}
		bp.Cost += r.CostUSD
		bp.Count++
	}

	trend := &CostTrend{Granularity: granularity}
	for _, bp := range buckets {
		trend.DataPoints = append(trend.DataPoints, *bp)
		trend.TotalCost += bp.Cost
	}
	sort.Slice(trend.DataPoints, func(i, j int) bool {
		return trend.DataPoints[i].Timestamp.Before(trend.DataPoints[j].Timestamp)
	})
	return trend
}

// GetExecutionPatterns returns execution patterns by hour-of-day and day-of-week.
func (d *DashboardService) GetExecutionPatterns(tenant string, period TimePeriod) *ExecutionPattern {
	d.analytics.mu.RLock()
	defer d.analytics.mu.RUnlock()

	pattern := &ExecutionPattern{}
	for _, r := range d.analytics.records {
		if !d.matchesTenant(r, tenant) {
			continue
		}
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}
		pattern.ByHour[r.RecordedAt.Hour()]++
		pattern.ByDayOfWeek[r.RecordedAt.Weekday()]++
	}
	return pattern
}

// Analytics returns the underlying Analytics engine.
func (d *DashboardService) Analytics() *Analytics {
	return d.analytics
}

func (d *DashboardService) matchesTenant(r CostRecord, tenant string) bool {
	if tenant == "" {
		return true
	}
	return r.Team == tenant || r.Namespace == tenant
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := (p / 100.0) * float64(len(sorted)-1)
	lower := int(math.Floor(idx))
	upper := int(math.Ceil(idx))
	if lower == upper || upper >= len(sorted) {
		return sorted[lower]
	}
	frac := idx - float64(lower)
	return sorted[lower]*(1-frac) + sorted[upper]*frac
}

func meanStdDev(values []float64) (float64, float64) {
	if len(values) == 0 {
		return 0, 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))

	var variance float64
	for _, v := range values {
		diff := v - mean
		variance += diff * diff
	}
	variance /= float64(len(values))
	return mean, math.Sqrt(variance)
}

func formatFloat(f float64) string {
	s := math.Round(f*100) / 100
	if s == float64(int(s)) {
		return fmt.Sprintf("%.2f", s)
	}
	return fmt.Sprintf("%.2f", s)
}

func bucketKey(t time.Time, granularity string) string {
	switch granularity {
	case "hourly":
		return t.Format("2006-01-02T15")
	case "weekly":
		year, week := t.ISOWeek()
		return fmt.Sprintf("%d-W%02d", year, week)
	default: // daily
		return t.Format("2006-01-02")
	}
}

func bucketTime(t time.Time, granularity string) time.Time {
	switch granularity {
	case "hourly":
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
	case "weekly":
		weekday := int(t.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		monday := t.AddDate(0, 0, -(weekday - 1))
		return time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, t.Location())
	default: // daily
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	}
}
