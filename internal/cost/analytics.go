package cost

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// Analytics provides per-model, per-workflow, and per-tenant cost analytics
// with forecasting and budget burn-rate alerts.
type Analytics struct {
	mu       sync.RWMutex
	records  []CostRecord
	budgets  map[string]*Budget // tenant/team → budget
	alerts   []Alert
}

// Budget defines spending limits for a tenant or team.
type Budget struct {
	Owner        string    `json:"owner"`
	MonthlyLimit float64   `json:"monthly_limit"`
	AlertAt      []float64 `json:"alert_at"` // fractions, e.g. [0.50, 0.80, 0.95]
	PeriodStart  time.Time `json:"period_start"`
}

// Alert represents a budget or anomaly alert.
type Alert struct {
	Type      string    `json:"type"` // budget_warning, budget_exceeded, anomaly
	Owner     string    `json:"owner"`
	Message   string    `json:"message"`
	Value     float64   `json:"value"`
	Threshold float64   `json:"threshold"`
	Timestamp time.Time `json:"timestamp"`
}

// CostBreakdown provides multi-dimensional cost analysis.
type CostBreakdown struct {
	TotalCost      float64                `json:"total_cost"`
	ByModel        map[string]float64     `json:"by_model"`
	ByProvider     map[string]float64     `json:"by_provider"`
	ByWorkflow     map[string]float64     `json:"by_workflow"`
	ByTeam         map[string]float64     `json:"by_team"`
	ByNamespace    map[string]float64     `json:"by_namespace"`
	DailyCosts     []DailyCost            `json:"daily_costs"`
	TopSteps       []StepCostSummary      `json:"top_steps"`
	Period         TimePeriod             `json:"period"`
}

// DailyCost tracks cost for a single day.
type DailyCost struct {
	Date    string  `json:"date"`
	Cost    float64 `json:"cost"`
	Records int     `json:"records"`
}

// StepCostSummary summarizes cost for a step across executions.
type StepCostSummary struct {
	StepID      string  `json:"step_id"`
	WorkflowID  string  `json:"workflow_id"`
	TotalCost   float64 `json:"total_cost"`
	AvgCost     float64 `json:"avg_cost"`
	Executions  int     `json:"executions"`
	Model       string  `json:"model"`
}

// TimePeriod defines a time range for analysis.
type TimePeriod struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Forecast represents a cost projection.
type Forecast struct {
	ProjectedMonthly float64   `json:"projected_monthly"`
	ProjectedDaily   float64   `json:"projected_daily"`
	BurnRate         float64   `json:"burn_rate_per_day"`
	DaysRemaining    float64   `json:"days_remaining"`
	BudgetExhausted  *string   `json:"budget_exhausted,omitempty"` // estimated date
	Confidence       float64   `json:"confidence"` // 0.0–1.0
	Trend            string    `json:"trend"`       // increasing, decreasing, stable
}

// NewAnalytics creates a new cost analytics engine.
func NewAnalytics() *Analytics {
	return &Analytics{
		budgets: make(map[string]*Budget),
	}
}

// Ingest adds cost records for analysis.
func (a *Analytics) Ingest(records []CostRecord) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.records = append(a.records, records...)
}

// IngestFromAttribution imports records from an Attribution tracker.
func (a *Analytics) IngestFromAttribution(attr *Attribution) {
	attr.mu.RLock()
	records := make([]CostRecord, len(attr.records))
	copy(records, attr.records)
	attr.mu.RUnlock()

	a.mu.Lock()
	a.records = append(a.records, records...)
	a.mu.Unlock()
}

// SetBudget configures spending limits for an owner.
func (a *Analytics) SetBudget(budget *Budget) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.budgets[budget.Owner] = budget
}

// GetBreakdown returns a multi-dimensional cost breakdown for a time period.
func (a *Analytics) GetBreakdown(period TimePeriod) *CostBreakdown {
	a.mu.RLock()
	defer a.mu.RUnlock()

	bd := &CostBreakdown{
		ByModel:     make(map[string]float64),
		ByProvider:  make(map[string]float64),
		ByWorkflow:  make(map[string]float64),
		ByTeam:      make(map[string]float64),
		ByNamespace: make(map[string]float64),
		Period:      period,
	}

	dailyMap := make(map[string]*DailyCost)
	stepMap := make(map[string]*StepCostSummary)

	for _, r := range a.records {
		if r.RecordedAt.Before(period.Start) || r.RecordedAt.After(period.End) {
			continue
		}

		bd.TotalCost += r.CostUSD

		if r.Model != "" {
			bd.ByModel[r.Model] += r.CostUSD
		}
		if r.Provider != "" {
			bd.ByProvider[r.Provider] += r.CostUSD
		}
		if r.WorkflowID != "" {
			bd.ByWorkflow[r.WorkflowID] += r.CostUSD
		}
		if r.Team != "" {
			bd.ByTeam[r.Team] += r.CostUSD
		}
		if r.Namespace != "" {
			bd.ByNamespace[r.Namespace] += r.CostUSD
		}

		// Daily aggregation
		day := r.RecordedAt.Format("2006-01-02")
		if dc, ok := dailyMap[day]; ok {
			dc.Cost += r.CostUSD
			dc.Records++
		} else {
			dailyMap[day] = &DailyCost{Date: day, Cost: r.CostUSD, Records: 1}
		}

		// Step-level aggregation
		stepKey := r.WorkflowID + ":" + r.StepID
		if sc, ok := stepMap[stepKey]; ok {
			sc.TotalCost += r.CostUSD
			sc.Executions++
			sc.AvgCost = sc.TotalCost / float64(sc.Executions)
		} else {
			stepMap[stepKey] = &StepCostSummary{
				StepID:     r.StepID,
				WorkflowID: r.WorkflowID,
				TotalCost:  r.CostUSD,
				AvgCost:    r.CostUSD,
				Executions: 1,
				Model:      r.Model,
			}
		}
	}

	// Sort daily costs
	for _, dc := range dailyMap {
		bd.DailyCosts = append(bd.DailyCosts, *dc)
	}
	sort.Slice(bd.DailyCosts, func(i, j int) bool {
		return bd.DailyCosts[i].Date < bd.DailyCosts[j].Date
	})

	// Top steps by cost
	for _, sc := range stepMap {
		bd.TopSteps = append(bd.TopSteps, *sc)
	}
	sort.Slice(bd.TopSteps, func(i, j int) bool {
		return bd.TopSteps[i].TotalCost > bd.TopSteps[j].TotalCost
	})
	if len(bd.TopSteps) > 20 {
		bd.TopSteps = bd.TopSteps[:20]
	}

	return bd
}

// GetForecast projects future spending based on historical data.
func (a *Analytics) GetForecast(owner string) *Forecast {
	a.mu.RLock()
	defer a.mu.RUnlock()

	now := time.Now().UTC()
	thirtyDaysAgo := now.AddDate(0, 0, -30)
	sevenDaysAgo := now.AddDate(0, 0, -7)

	var total30d, total7d float64
	var count30d, count7d int

	for _, r := range a.records {
		matchOwner := owner == "" || r.Team == owner || r.Namespace == owner
		if !matchOwner {
			continue
		}
		if !r.RecordedAt.Before(thirtyDaysAgo) {
			total30d += r.CostUSD
			count30d++
		}
		if !r.RecordedAt.Before(sevenDaysAgo) {
			total7d += r.CostUSD
			count7d++
		}
	}

	// Calculate daily burn rates
	dailyBurn30d := total30d / 30.0
	dailyBurn7d := total7d / 7.0

	// Use weighted average favoring recent data
	burnRate := dailyBurn30d*0.3 + dailyBurn7d*0.7

	// Determine trend
	trend := "stable"
	if dailyBurn30d > 0 {
		ratio := dailyBurn7d / dailyBurn30d
		if ratio > 1.15 {
			trend = "increasing"
		} else if ratio < 0.85 {
			trend = "decreasing"
		}
	}

	forecast := &Forecast{
		ProjectedDaily:   burnRate,
		ProjectedMonthly: burnRate * 30,
		BurnRate:         burnRate,
		Confidence:       math.Min(float64(count30d)/100.0, 1.0),
		Trend:            trend,
	}

	// Budget exhaustion projection
	if budget, ok := a.budgets[owner]; ok && burnRate > 0 {
		spent := a.ownerSpentInPeriod(owner, budget.PeriodStart, now)
		remaining := budget.MonthlyLimit - spent
		if remaining > 0 {
			daysRemaining := remaining / burnRate
			forecast.DaysRemaining = daysRemaining
			exhaustionDate := now.Add(time.Duration(daysRemaining*24) * time.Hour).Format("2006-01-02")
			forecast.BudgetExhausted = &exhaustionDate
		} else {
			forecast.DaysRemaining = 0
			exhaustedNow := "already exhausted"
			forecast.BudgetExhausted = &exhaustedNow
		}
	}

	return forecast
}

// CheckBudgets evaluates all budgets and returns new alerts.
func (a *Analytics) CheckBudgets() []Alert {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now().UTC()
	var newAlerts []Alert

	for owner, budget := range a.budgets {
		spent := a.ownerSpentInPeriod(owner, budget.PeriodStart, now)
		ratio := spent / budget.MonthlyLimit

		for _, threshold := range budget.AlertAt {
			if ratio >= threshold {
				alert := Alert{
					Type:      "budget_warning",
					Owner:     owner,
					Value:     spent,
					Threshold: budget.MonthlyLimit * threshold,
					Timestamp: now,
				}

				if ratio >= 1.0 {
					alert.Type = "budget_exceeded"
					alert.Message = fmt.Sprintf("%s has exceeded budget: $%.2f / $%.2f (%.0f%%)",
						owner, spent, budget.MonthlyLimit, ratio*100)
				} else {
					alert.Message = fmt.Sprintf("%s at %.0f%% of budget: $%.2f / $%.2f",
						owner, ratio*100, spent, budget.MonthlyLimit)
				}

				// Avoid duplicate alerts
				if !a.hasRecentAlert(owner, alert.Type, threshold) {
					newAlerts = append(newAlerts, alert)
					a.alerts = append(a.alerts, alert)
				}
				break // Only fire highest threshold
			}
		}
	}

	return newAlerts
}

func (a *Analytics) ownerSpentInPeriod(owner string, start, end time.Time) float64 {
	total := 0.0
	for _, r := range a.records {
		if (r.Team == owner || r.Namespace == owner) &&
			!r.RecordedAt.Before(start) && !r.RecordedAt.After(end) {
			total += r.CostUSD
		}
	}
	return total
}

func (a *Analytics) hasRecentAlert(owner, alertType string, threshold float64) bool {
	cutoff := time.Now().Add(-time.Hour)
	for _, alert := range a.alerts {
		if alert.Owner == owner && alert.Type == alertType &&
			alert.Threshold == threshold && alert.Timestamp.After(cutoff) {
			return true
		}
	}
	return false
}

// GetAlerts returns all recorded alerts.
func (a *Analytics) GetAlerts() []Alert {
	a.mu.RLock()
	defer a.mu.RUnlock()
	result := make([]Alert, len(a.alerts))
	copy(result, a.alerts)
	return result
}
