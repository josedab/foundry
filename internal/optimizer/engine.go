// Package optimizer provides an AI-powered analysis engine that mines execution
// history to suggest workflow optimizations including cheaper model substitutions,
// better parallelism, timeout tuning, and cost-saving retry strategies.
package optimizer

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// SuggestionType classifies optimization suggestions.
type SuggestionType string

const (
	SuggestionModelDowngrade   SuggestionType = "model_downgrade"
	SuggestionParallelism      SuggestionType = "parallelism"
	SuggestionTimeoutTuning    SuggestionType = "timeout_tuning"
	SuggestionRetryStrategy    SuggestionType = "retry_strategy"
	SuggestionCostReduction    SuggestionType = "cost_reduction"
	SuggestionBudgetAdjustment SuggestionType = "budget_adjustment"
)

// Priority classifies the urgency of a suggestion.
type Priority string

const (
	PriorityHigh   Priority = "high"
	PriorityMedium Priority = "medium"
	PriorityLow    Priority = "low"
)

// Suggestion represents a single optimization recommendation.
type Suggestion struct {
	ID              string         `json:"id"`
	Type            SuggestionType `json:"type"`
	Priority        Priority       `json:"priority"`
	StepID          string         `json:"step_id,omitempty"`
	Title           string         `json:"title"`
	Description     string         `json:"description"`
	CurrentValue    string         `json:"current_value,omitempty"`
	SuggestedValue  string         `json:"suggested_value,omitempty"`
	EstimatedSaving float64        `json:"estimated_saving_usd,omitempty"`
	Confidence      float64        `json:"confidence"` // 0.0 - 1.0
}

// AnalysisResult contains the complete optimization analysis for a workflow.
type AnalysisResult struct {
	WorkflowID     string          `json:"workflow_id"`
	WorkflowName   string          `json:"workflow_name"`
	Suggestions    []Suggestion    `json:"suggestions"`
	ExecutionStats *ExecutionStats `json:"execution_stats"`
	AnalyzedAt     time.Time       `json:"analyzed_at"`
}

// ExecutionStats summarizes historical execution data.
type ExecutionStats struct {
	TotalExecutions int     `json:"total_executions"`
	SuccessRate     float64 `json:"success_rate"`
	AvgCostUSD      float64 `json:"avg_cost_usd"`
	MaxCostUSD      float64 `json:"max_cost_usd"`
	MinCostUSD      float64 `json:"min_cost_usd"`
	AvgDurationSecs float64 `json:"avg_duration_secs"`
	TotalCostUSD    float64 `json:"total_cost_usd"`
}

// StepStats summarizes historical step execution data.
type StepStats struct {
	StepID          string  `json:"step_id"`
	TotalExecutions int     `json:"total_executions"`
	SuccessRate     float64 `json:"success_rate"`
	AvgCostUSD      float64 `json:"avg_cost_usd"`
	AvgDurationSecs float64 `json:"avg_duration_secs"`
	AvgRetries      float64 `json:"avg_retries"`
	FailureRate     float64 `json:"failure_rate"`
}

// ModelAlternative represents a cheaper model option.
type ModelAlternative struct {
	CurrentModel  string  `json:"current_model"`
	SuggestModel  string  `json:"suggested_model"`
	CostRatio     float64 `json:"cost_ratio"`
	QualityImpact string  `json:"quality_impact"` // minimal, moderate, significant
}

// Predefined model downgrade paths
var modelDowngrades = []ModelAlternative{
	{CurrentModel: "gpt-4o", SuggestModel: "gpt-4o-mini", CostRatio: 0.03, QualityImpact: "moderate"},
	{CurrentModel: "claude-sonnet-4-20250514", SuggestModel: "claude-3-5-haiku-20241022", CostRatio: 0.1, QualityImpact: "moderate"},
	{CurrentModel: "gemini-pro", SuggestModel: "gemini-flash", CostRatio: 0.1, QualityImpact: "minimal"},
}

// Engine performs workflow optimization analysis.
type Engine struct {
	store  store.Store
	logger *slog.Logger
}

// NewEngine creates a new optimization engine.
func NewEngine(s store.Store, logger *slog.Logger) *Engine {
	return &Engine{store: s, logger: logger}
}

// Analyze performs a full optimization analysis on a workflow.
func (e *Engine) Analyze(ctx context.Context, workflowID string) (*AnalysisResult, error) {
	wf, err := e.store.GetWorkflow(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("workflow %s not found: %w", workflowID, err)
	}

	execs, err := e.store.ListExecutions(ctx, workflowID, 100, 0)
	if err != nil {
		return nil, fmt.Errorf("listing executions: %w", err)
	}

	execStats := e.computeExecutionStats(execs)
	stepStatsMap := e.computeStepStats(ctx, execs)

	var suggestions []Suggestion
	sid := 0
	nextID := func() string {
		sid++
		return fmt.Sprintf("opt-%d", sid)
	}

	// Rule 1: Model downgrade suggestions
	for _, step := range wf.Steps {
		if step.Config == nil {
			continue
		}
		modelName, _ := step.Config["model"].(string)
		if modelName == "" {
			continue
		}
		for _, alt := range modelDowngrades {
			if modelName == alt.CurrentModel {
				ss := stepStatsMap[step.ID]
				if ss.SuccessRate >= 0.95 {
					saving := ss.AvgCostUSD * (1.0 - alt.CostRatio) * float64(execStats.TotalExecutions)
					suggestions = append(suggestions, Suggestion{
						ID:              nextID(),
						Type:            SuggestionModelDowngrade,
						Priority:        PriorityHigh,
						StepID:          step.ID,
						Title:           fmt.Sprintf("Downgrade %s to %s", alt.CurrentModel, alt.SuggestModel),
						Description:     fmt.Sprintf("Step %q has %.0f%% success rate with %s. Switching to %s could save ~$%.2f with %s quality impact.", step.Name, ss.SuccessRate*100, alt.CurrentModel, alt.SuggestModel, saving, alt.QualityImpact),
						CurrentValue:    alt.CurrentModel,
						SuggestedValue:  alt.SuggestModel,
						EstimatedSaving: saving,
						Confidence:      0.8,
					})
				}
			}
		}
	}

	// Rule 2: Parallelism opportunities
	depGraph := buildDependencyGraph(wf)
	for _, step := range wf.Steps {
		if len(step.Dependencies) == 0 {
			continue
		}
		for _, otherStep := range wf.Steps {
			if otherStep.ID == step.ID {
				continue
			}
			if len(otherStep.Dependencies) == 0 {
				continue
			}
			if !dependsOn(depGraph, step.ID, otherStep.ID) && !dependsOn(depGraph, otherStep.ID, step.ID) {
				if hasSameDeps(step, otherStep) {
					suggestions = append(suggestions, Suggestion{
						ID:          nextID(),
						Type:        SuggestionParallelism,
						Priority:    PriorityMedium,
						Title:       fmt.Sprintf("Steps %q and %q can run in parallel", step.Name, otherStep.Name),
						Description: fmt.Sprintf("Steps share the same dependencies and are independent — ensure they don't have artificial sequential constraints."),
						Confidence:  0.9,
					})
				}
			}
		}
	}

	// Rule 3: Timeout tuning
	for _, step := range wf.Steps {
		ss := stepStatsMap[step.ID]
		if ss.TotalExecutions < 5 {
			continue
		}
		if step.Timeout > 0 {
			avgDur := time.Duration(ss.AvgDurationSecs * float64(time.Second))
			if avgDur > 0 && step.Timeout > avgDur*5 {
				suggested := time.Duration(math.Ceil(float64(avgDur)*3/float64(time.Second))) * time.Second
				suggestions = append(suggestions, Suggestion{
					ID:             nextID(),
					Type:           SuggestionTimeoutTuning,
					Priority:       PriorityLow,
					StepID:         step.ID,
					Title:          fmt.Sprintf("Reduce timeout for %q", step.Name),
					Description:    fmt.Sprintf("Average duration is %s but timeout is %s. A tighter timeout improves failure detection.", avgDur.Round(time.Millisecond), step.Timeout),
					CurrentValue:   step.Timeout.String(),
					SuggestedValue: suggested.String(),
					Confidence:     0.7,
				})
			}
		}
	}

	// Rule 4: Retry strategy optimization
	for _, step := range wf.Steps {
		ss := stepStatsMap[step.ID]
		if ss.TotalExecutions < 5 {
			continue
		}
		if ss.AvgRetries > 0.5 && step.RetryPolicy == nil {
			suggestions = append(suggestions, Suggestion{
				ID:             nextID(),
				Type:           SuggestionRetryStrategy,
				Priority:       PriorityMedium,
				StepID:         step.ID,
				Title:          fmt.Sprintf("Add retry policy to %q", step.Name),
				Description:    fmt.Sprintf("Step has %.1f average retries but no explicit retry policy. Adding exponential backoff could improve reliability.", ss.AvgRetries),
				SuggestedValue: "max_attempts: 3, backoff_factor: 2.0",
				Confidence:     0.75,
			})
		}
		if step.RetryPolicy != nil && ss.FailureRate < 0.01 && step.RetryPolicy.MaxAttempts > 3 {
			suggestions = append(suggestions, Suggestion{
				ID:             nextID(),
				Type:           SuggestionRetryStrategy,
				Priority:       PriorityLow,
				StepID:         step.ID,
				Title:          fmt.Sprintf("Reduce max retries for %q", step.Name),
				Description:    fmt.Sprintf("Step rarely fails (%.1f%% failure rate) but has %d max attempts. Reducing retries saves cost on rare failure scenarios.", ss.FailureRate*100, step.RetryPolicy.MaxAttempts),
				CurrentValue:   fmt.Sprintf("max_attempts: %d", step.RetryPolicy.MaxAttempts),
				SuggestedValue: "max_attempts: 2",
				Confidence:     0.7,
			})
		}
	}

	// Rule 5: Budget adjustment
	if execStats.TotalExecutions >= 5 {
		if wf.CostBudget > 0 && execStats.AvgCostUSD < wf.CostBudget*0.3 {
			suggestions = append(suggestions, Suggestion{
				ID:              nextID(),
				Type:            SuggestionBudgetAdjustment,
				Priority:        PriorityLow,
				Title:           "Cost budget is significantly overprovisioned",
				Description:     fmt.Sprintf("Average execution cost is $%.4f but budget is $%.2f. Consider reducing to $%.2f.", execStats.AvgCostUSD, wf.CostBudget, execStats.MaxCostUSD*1.5),
				CurrentValue:    fmt.Sprintf("$%.2f", wf.CostBudget),
				SuggestedValue:  fmt.Sprintf("$%.2f", execStats.MaxCostUSD*1.5),
				EstimatedSaving: 0,
				Confidence:      0.85,
			})
		}
	}

	// Sort by priority
	sort.Slice(suggestions, func(i, j int) bool {
		prio := map[Priority]int{PriorityHigh: 0, PriorityMedium: 1, PriorityLow: 2}
		return prio[suggestions[i].Priority] < prio[suggestions[j].Priority]
	})

	return &AnalysisResult{
		WorkflowID:     wf.ID,
		WorkflowName:   wf.Name,
		Suggestions:    suggestions,
		ExecutionStats: execStats,
		AnalyzedAt:     time.Now().UTC(),
	}, nil
}

func (e *Engine) computeExecutionStats(execs []*model.Execution) *ExecutionStats {
	stats := &ExecutionStats{TotalExecutions: len(execs)}
	if len(execs) == 0 {
		return stats
	}

	var totalCost float64
	var totalDur float64
	var completed int
	stats.MinCostUSD = math.MaxFloat64

	for _, ex := range execs {
		totalCost += ex.TotalCost
		if ex.TotalCost > stats.MaxCostUSD {
			stats.MaxCostUSD = ex.TotalCost
		}
		if ex.TotalCost < stats.MinCostUSD {
			stats.MinCostUSD = ex.TotalCost
		}
		if ex.Status == model.ExecutionCompleted {
			completed++
		}
		if ex.StartedAt != nil && ex.CompletedAt != nil {
			totalDur += ex.CompletedAt.Sub(*ex.StartedAt).Seconds()
		}
	}

	stats.TotalCostUSD = totalCost
	stats.AvgCostUSD = totalCost / float64(len(execs))
	stats.SuccessRate = float64(completed) / float64(len(execs))
	if completed > 0 {
		stats.AvgDurationSecs = totalDur / float64(completed)
	}
	if stats.MinCostUSD == math.MaxFloat64 {
		stats.MinCostUSD = 0
	}

	return stats
}

func (e *Engine) computeStepStats(ctx context.Context, execs []*model.Execution) map[string]StepStats {
	result := make(map[string]StepStats)

	for _, ex := range execs {
		steps, err := e.store.ListStepExecutions(ctx, ex.ID)
		if err != nil {
			continue
		}
		for _, se := range steps {
			ss := result[se.StepID]
			ss.StepID = se.StepID
			ss.TotalExecutions++
			ss.AvgCostUSD += se.ActualCost
			ss.AvgRetries += float64(se.Attempt - 1)
			if se.Status == model.StepCompleted {
				// success
			} else if se.Status == model.StepFailed {
				ss.FailureRate++
			}
			if se.StartedAt != nil && se.CompletedAt != nil {
				ss.AvgDurationSecs += se.CompletedAt.Sub(*se.StartedAt).Seconds()
			}
			result[se.StepID] = ss
		}
	}

	for id, ss := range result {
		if ss.TotalExecutions > 0 {
			failures := ss.FailureRate
			ss.AvgCostUSD /= float64(ss.TotalExecutions)
			ss.AvgRetries /= float64(ss.TotalExecutions)
			ss.AvgDurationSecs /= float64(ss.TotalExecutions)
			ss.FailureRate = failures / float64(ss.TotalExecutions)
			ss.SuccessRate = 1.0 - ss.FailureRate
		}
		result[id] = ss
	}

	return result
}

func buildDependencyGraph(wf *model.Workflow) map[string][]string {
	graph := make(map[string][]string)
	for _, step := range wf.Steps {
		graph[step.ID] = step.Dependencies
	}
	return graph
}

func dependsOn(graph map[string][]string, a, b string) bool {
	visited := make(map[string]bool)
	var dfs func(node string) bool
	dfs = func(node string) bool {
		if node == b {
			return true
		}
		if visited[node] {
			return false
		}
		visited[node] = true
		for _, dep := range graph[node] {
			if dfs(dep) {
				return true
			}
		}
		return false
	}
	return dfs(a)
}

func hasSameDeps(a, b model.Step) bool {
	if len(a.Dependencies) != len(b.Dependencies) {
		return false
	}
	deps := make(map[string]bool)
	for _, d := range a.Dependencies {
		deps[d] = true
	}
	for _, d := range b.Dependencies {
		if !deps[d] {
			return false
		}
	}
	return true
}
