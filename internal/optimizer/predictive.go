package optimizer

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// CostRecord stores historical cost data for analysis.
type CostRecord struct {
	WorkflowID  string    `json:"workflow_id"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	ModelUsed   string    `json:"model_used,omitempty"`
	CostUSD     float64   `json:"cost_usd"`
	DurationMs  float64   `json:"duration_ms"`
	TokensUsed  int       `json:"tokens_used,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}

// CostDistribution represents percentile distributions.
type CostDistribution struct {
	P50     float64 `json:"p50"`
	P75     float64 `json:"p75"`
	P90     float64 `json:"p90"`
	P95     float64 `json:"p95"`
	P99     float64 `json:"p99"`
	Mean    float64 `json:"mean"`
	StdDev  float64 `json:"std_dev"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Count   int     `json:"count"`
}

// Anomaly represents a cost or latency anomaly.
type Anomaly struct {
	Type        string    `json:"type"` // cost_spike, latency_spike, error_rate
	WorkflowID  string    `json:"workflow_id"`
	StepID      string    `json:"step_id,omitempty"`
	Severity    string    `json:"severity"` // warning, critical
	Description string    `json:"description"`
	Value       float64   `json:"value"`
	Threshold   float64   `json:"threshold"`
	DetectedAt  time.Time `json:"detected_at"`
}

// WhatIfScenario defines a hypothetical change to simulate.
type WhatIfScenario struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Changes     []WhatIfChange         `json:"changes"`
}

// WhatIfChange represents a single change in a what-if scenario.
type WhatIfChange struct {
	StepID     string `json:"step_id"`
	ChangeType string `json:"change_type"` // model_swap, add_cache, parallelize, remove_step
	FromValue  string `json:"from_value,omitempty"`
	ToValue    string `json:"to_value,omitempty"`
}

// WhatIfResult contains the simulation result.
type WhatIfResult struct {
	Scenario        WhatIfScenario    `json:"scenario"`
	CurrentCost     float64           `json:"current_cost_usd"`
	ProjectedCost   float64           `json:"projected_cost_usd"`
	CostSaving      float64           `json:"cost_saving_usd"`
	SavingPercent   float64           `json:"saving_percent"`
	CurrentLatency  float64           `json:"current_latency_ms"`
	ProjectedLatency float64          `json:"projected_latency_ms"`
	RiskAssessment  string            `json:"risk_assessment"`
	StepImpacts     []StepImpact      `json:"step_impacts"`
}

// StepImpact describes how a change affects a specific step.
type StepImpact struct {
	StepID        string  `json:"step_id"`
	CurrentCost   float64 `json:"current_cost_usd"`
	ProjectedCost float64 `json:"projected_cost_usd"`
	CostChange    float64 `json:"cost_change_pct"`
}

// CostAggregation provides cost breakdowns by different dimensions.
type CostAggregation struct {
	ByWorkflow map[string]float64 `json:"by_workflow"`
	ByStep     map[string]float64 `json:"by_step"`
	ByModel    map[string]float64 `json:"by_model"`
	ByDay      map[string]float64 `json:"by_day"`
	Total      float64            `json:"total_usd"`
}

// PredictiveEngine extends the optimizer with predictive cost analysis.
type PredictiveEngine struct {
	store       store.Store
	costHistory []CostRecord
	mu          sync.RWMutex
	logger      *slog.Logger
}

// NewPredictiveEngine creates a new predictive cost optimizer.
func NewPredictiveEngine(s store.Store, logger *slog.Logger) *PredictiveEngine {
	return &PredictiveEngine{
		store:  s,
		logger: logger,
	}
}

// RecordCost adds a cost data point to the history.
func (pe *PredictiveEngine) RecordCost(record CostRecord) {
	pe.mu.Lock()
	defer pe.mu.Unlock()

	if record.Timestamp.IsZero() {
		record.Timestamp = time.Now().UTC()
	}
	pe.costHistory = append(pe.costHistory, record)

	// Cap history size
	const maxHistory = 100000
	if len(pe.costHistory) > maxHistory {
		pe.costHistory = pe.costHistory[len(pe.costHistory)-maxHistory:]
	}
}

// GetCostDistribution computes percentile distributions for a workflow.
func (pe *PredictiveEngine) GetCostDistribution(workflowID string) *CostDistribution {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	var costs []float64
	for _, r := range pe.costHistory {
		if r.WorkflowID == workflowID {
			costs = append(costs, r.CostUSD)
		}
	}

	return computeDistribution(costs)
}

// GetStepCostDistribution computes percentile distributions for a specific step.
func (pe *PredictiveEngine) GetStepCostDistribution(workflowID, stepID string) *CostDistribution {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	var costs []float64
	for _, r := range pe.costHistory {
		if r.WorkflowID == workflowID && r.StepID == stepID {
			costs = append(costs, r.CostUSD)
		}
	}

	return computeDistribution(costs)
}

// AggregateCosts provides cost breakdowns by workflow, step, model, and time.
func (pe *PredictiveEngine) AggregateCosts() *CostAggregation {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	agg := &CostAggregation{
		ByWorkflow: make(map[string]float64),
		ByStep:     make(map[string]float64),
		ByModel:    make(map[string]float64),
		ByDay:      make(map[string]float64),
	}

	for _, r := range pe.costHistory {
		agg.ByWorkflow[r.WorkflowID] += r.CostUSD
		agg.ByStep[r.StepID] += r.CostUSD
		if r.ModelUsed != "" {
			agg.ByModel[r.ModelUsed] += r.CostUSD
		}
		day := r.Timestamp.Format("2006-01-02")
		agg.ByDay[day] += r.CostUSD
		agg.Total += r.CostUSD
	}

	return agg
}

// DetectAnomalies scans cost history for anomalies using z-score detection.
func (pe *PredictiveEngine) DetectAnomalies(workflowID string, zThreshold float64) []Anomaly {
	pe.mu.RLock()
	defer pe.mu.RUnlock()

	if zThreshold <= 0 {
		zThreshold = 2.0
	}

	// Group costs by step
	stepCosts := make(map[string][]float64)
	for _, r := range pe.costHistory {
		if r.WorkflowID == workflowID {
			stepCosts[r.StepID] = append(stepCosts[r.StepID], r.CostUSD)
		}
	}

	var anomalies []Anomaly
	now := time.Now().UTC()

	for stepID, costs := range stepCosts {
		if len(costs) < 5 {
			continue
		}

		m := meanf(costs)
		sd := stddevf(costs)
		if sd == 0 {
			continue
		}

		// Check the last few data points
		checkCount := 3
		if checkCount > len(costs) {
			checkCount = len(costs)
		}
		for i := len(costs) - checkCount; i < len(costs); i++ {
			zScore := (costs[i] - m) / sd
			if zScore > zThreshold {
				severity := "warning"
				if zScore > zThreshold*1.5 {
					severity = "critical"
				}
				anomalies = append(anomalies, Anomaly{
					Type:        "cost_spike",
					WorkflowID:  workflowID,
					StepID:      stepID,
					Severity:    severity,
					Description: fmt.Sprintf("Cost $%.4f is %.1f standard deviations above mean $%.4f", costs[i], zScore, m),
					Value:       costs[i],
					Threshold:   m + sd*zThreshold,
					DetectedAt:  now,
				})
			}
		}
	}

	return anomalies
}

// SimulateWhatIf runs a what-if cost simulation.
func (pe *PredictiveEngine) SimulateWhatIf(ctx context.Context, workflowID string, scenario WhatIfScenario) (*WhatIfResult, error) {
	wf, err := pe.store.GetWorkflow(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("workflow not found: %w", err)
	}

	pe.mu.RLock()
	defer pe.mu.RUnlock()

	// Compute current costs per step
	stepCosts := make(map[string]float64)
	stepCounts := make(map[string]int)
	for _, r := range pe.costHistory {
		if r.WorkflowID == workflowID {
			stepCosts[r.StepID] += r.CostUSD
			stepCounts[r.StepID]++
		}
	}
	for sid, total := range stepCosts {
		if stepCounts[sid] > 0 {
			stepCosts[sid] = total / float64(stepCounts[sid])
		}
	}

	// If no historical data, use cost model estimates
	if len(stepCosts) == 0 {
		for _, step := range wf.Steps {
			if step.CostModel != nil {
				stepCosts[step.ID] = step.CostModel.EstimatedCostUSD
			}
		}
	}

	currentTotal := 0.0
	for _, cost := range stepCosts {
		currentTotal += cost
	}

	// Apply changes
	projectedCosts := make(map[string]float64)
	for k, v := range stepCosts {
		projectedCosts[k] = v
	}

	for _, change := range scenario.Changes {
		switch change.ChangeType {
		case "model_swap":
			// Apply model downgrade cost ratios
			for _, alt := range modelDowngrades {
				if alt.CurrentModel == change.FromValue && alt.SuggestModel == change.ToValue {
					projectedCosts[change.StepID] *= alt.CostRatio
				}
			}
		case "add_cache":
			// Assume 30% cache hit rate
			projectedCosts[change.StepID] *= 0.7
		case "remove_step":
			projectedCosts[change.StepID] = 0
		case "parallelize":
			// No cost change, but latency improvement
		}
	}

	projectedTotal := 0.0
	for _, cost := range projectedCosts {
		projectedTotal += cost
	}

	saving := currentTotal - projectedTotal
	savingPct := 0.0
	if currentTotal > 0 {
		savingPct = (saving / currentTotal) * 100
	}

	risk := "low"
	if savingPct > 50 {
		risk = "high"
	} else if savingPct > 25 {
		risk = "medium"
	}

	var impacts []StepImpact
	for _, step := range wf.Steps {
		current := stepCosts[step.ID]
		projected := projectedCosts[step.ID]
		changePct := 0.0
		if current > 0 {
			changePct = ((projected - current) / current) * 100
		}
		impacts = append(impacts, StepImpact{
			StepID:        step.ID,
			CurrentCost:   current,
			ProjectedCost: projected,
			CostChange:    changePct,
		})
	}

	return &WhatIfResult{
		Scenario:       scenario,
		CurrentCost:    currentTotal,
		ProjectedCost:  projectedTotal,
		CostSaving:     saving,
		SavingPercent:  savingPct,
		RiskAssessment: risk,
		StepImpacts:    impacts,
	}, nil
}

// Recommend generates automated optimization recommendations based on historical data.
func (pe *PredictiveEngine) Recommend(ctx context.Context, workflowID string) ([]Suggestion, error) {
	wf, err := pe.store.GetWorkflow(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("workflow not found: %w", err)
	}

	pe.mu.RLock()
	defer pe.mu.RUnlock()

	var suggestions []Suggestion
	sid := 0
	nextID := func() string {
		sid++
		return fmt.Sprintf("pred-%d", sid)
	}

	// Analyze step costs
	stepCosts := make(map[string][]float64)
	for _, r := range pe.costHistory {
		if r.WorkflowID == workflowID {
			stepCosts[r.StepID] = append(stepCosts[r.StepID], r.CostUSD)
		}
	}

	// Caching recommendations: steps with low variance are good cache candidates
	for _, step := range wf.Steps {
		costs := stepCosts[step.ID]
		if len(costs) < 10 {
			continue
		}
		sd := stddevf(costs)
		m := meanf(costs)
		if m > 0 && sd/m < 0.1 && step.Type == model.StepTypeInference {
			suggestions = append(suggestions, Suggestion{
				ID:              nextID(),
				Type:            SuggestionCostReduction,
				Priority:        PriorityMedium,
				StepID:          step.ID,
				Title:           fmt.Sprintf("Enable caching for %q", step.Name),
				Description:     fmt.Sprintf("Step has low cost variance (CV=%.2f), suggesting consistent inputs that would benefit from semantic caching.", sd/m),
				EstimatedSaving: m * 0.3 * float64(len(costs)),
				Confidence:      0.75,
			})
		}
	}

	// Model downgrade recommendations based on cost data
	for _, step := range wf.Steps {
		if step.Config == nil {
			continue
		}
		modelName, _ := step.Config["model"].(string)
		costs := stepCosts[step.ID]
		if modelName == "" || len(costs) < 5 {
			continue
		}
		avgCost := meanf(costs)
		for _, alt := range modelDowngrades {
			if modelName == alt.CurrentModel && avgCost > 0.01 {
				suggestions = append(suggestions, Suggestion{
					ID:              nextID(),
					Type:            SuggestionModelDowngrade,
					Priority:        PriorityHigh,
					StepID:          step.ID,
					Title:           fmt.Sprintf("Consider %s → %s for %q", alt.CurrentModel, alt.SuggestModel, step.Name),
					Description:     fmt.Sprintf("Average cost $%.4f per execution. Downgrade could save ~%.0f%% with %s quality impact.", avgCost, (1-alt.CostRatio)*100, alt.QualityImpact),
					CurrentValue:    alt.CurrentModel,
					SuggestedValue:  alt.SuggestModel,
					EstimatedSaving: avgCost * (1 - alt.CostRatio) * float64(len(costs)),
					Confidence:      0.8,
				})
			}
		}
	}

	// Sort by estimated saving descending
	sort.Slice(suggestions, func(i, j int) bool {
		return suggestions[i].EstimatedSaving > suggestions[j].EstimatedSaving
	})

	return suggestions, nil
}

// computeDistribution computes percentile statistics for a sorted set of values.
func computeDistribution(values []float64) *CostDistribution {
	dist := &CostDistribution{Count: len(values)}
	if len(values) == 0 {
		return dist
	}

	sort.Float64s(values)

	dist.Min = values[0]
	dist.Max = values[len(values)-1]
	dist.Mean = meanf(values)
	dist.StdDev = stddevf(values)
	dist.P50 = percentile(values, 50)
	dist.P75 = percentile(values, 75)
	dist.P90 = percentile(values, 90)
	dist.P95 = percentile(values, 95)
	dist.P99 = percentile(values, 99)

	return dist
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := (p / 100.0) * float64(len(sorted)-1)
	lower := int(math.Floor(idx))
	upper := int(math.Ceil(idx))
	if lower == upper {
		return sorted[lower]
	}
	frac := idx - float64(lower)
	return sorted[lower]*(1-frac) + sorted[upper]*frac
}

func meanf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func stddevf(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	m := meanf(values)
	sumSq := 0.0
	for _, v := range values {
		d := v - m
		sumSq += d * d
	}
	return math.Sqrt(sumSq / float64(len(values)-1))
}
