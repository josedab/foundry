package optimizer

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ApplyStatus describes the outcome of applying a single suggestion.
type ApplyStatus string

const (
	StatusApplied ApplyStatus = "applied"
	StatusSkipped ApplyStatus = "skipped"
	StatusFailed  ApplyStatus = "failed"
)

// DryRunChange describes a single change that would be made.
type DryRunChange struct {
	SuggestionID    string  `json:"suggestion_id"`
	Type            string  `json:"type"`
	StepID          string  `json:"step_id,omitempty"`
	Title           string  `json:"title"`
	CurrentValue    string  `json:"current_value,omitempty"`
	SuggestedValue  string  `json:"suggested_value,omitempty"`
	ProjectedSaving float64 `json:"projected_saving_usd"`
	Confidence      float64 `json:"confidence"`
}

// DryRunResult shows what changes would be made without applying them.
type DryRunResult struct {
	WorkflowID      string         `json:"workflow_id"`
	Changes         []DryRunChange `json:"changes"`
	TotalProjected  float64        `json:"total_projected_saving_usd"`
	SuggestionCount int            `json:"suggestion_count"`
	AnalyzedAt      time.Time      `json:"analyzed_at"`
}

// AppliedSuggestion records the outcome of applying a single suggestion.
type AppliedSuggestion struct {
	SuggestionID string      `json:"suggestion_id"`
	Status       ApplyStatus `json:"status"`
	Message      string      `json:"message,omitempty"`
}

// ApplyResult records what was applied.
type ApplyResult struct {
	WorkflowID  string              `json:"workflow_id"`
	Applied     []AppliedSuggestion `json:"applied"`
	TotalSaving float64             `json:"total_projected_saving_usd"`
	AppliedAt   time.Time           `json:"applied_at"`
}

// OutcomeRecord tracks an applied suggestion's real-world result.
type OutcomeRecord struct {
	SuggestionID   string    `json:"suggestion_id"`
	ActualSaving   float64   `json:"actual_saving_usd"`
	Success        bool      `json:"success"`
	RecordedAt     time.Time `json:"recorded_at"`
}

// TypeBreakdown aggregates effectiveness per suggestion type.
type TypeBreakdown struct {
	Type            string  `json:"type"`
	Count           int     `json:"count"`
	SuccessCount    int     `json:"success_count"`
	ProjectedTotal  float64 `json:"projected_total_usd"`
	ActualTotal     float64 `json:"actual_total_usd"`
}

// EffectivenessReport summarises how well suggestions perform.
type EffectivenessReport struct {
	TotalApplied      int             `json:"total_applied"`
	SuccessRate       float64         `json:"success_rate"`
	ProjectedSavings  float64         `json:"projected_savings_usd"`
	ActualSavings     float64         `json:"actual_savings_usd"`
	PerTypeBreakdown  []TypeBreakdown `json:"per_type_breakdown"`
	GeneratedAt       time.Time       `json:"generated_at"`
}

// FeedbackLoop tracks applied suggestions and measures actual vs projected savings.
type FeedbackLoop struct {
	mu        sync.RWMutex
	outcomes  []OutcomeRecord
	projected map[string]float64        // suggestionID -> projected saving
	types     map[string]SuggestionType // suggestionID -> type
}

// NewFeedbackLoop creates a new FeedbackLoop.
func NewFeedbackLoop() *FeedbackLoop {
	return &FeedbackLoop{
		projected: make(map[string]float64),
		types:     make(map[string]SuggestionType),
	}
}

func (fl *FeedbackLoop) track(s Suggestion) {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	fl.projected[s.ID] = s.EstimatedSaving
	fl.types[s.ID] = s.Type
}

// RecordOutcome records whether a suggestion helped.
func (fl *FeedbackLoop) RecordOutcome(suggestionID string, actualSaving float64, success bool) {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	fl.outcomes = append(fl.outcomes, OutcomeRecord{
		SuggestionID: suggestionID,
		ActualSaving: actualSaving,
		Success:      success,
		RecordedAt:   time.Now().UTC(),
	})
}

// GetEffectiveness returns a report on how well suggestions perform.
func (fl *FeedbackLoop) GetEffectiveness() *EffectivenessReport {
	fl.mu.RLock()
	defer fl.mu.RUnlock()

	report := &EffectivenessReport{
		TotalApplied: len(fl.outcomes),
		GeneratedAt:  time.Now().UTC(),
	}

	if len(fl.outcomes) == 0 {
		return report
	}

	byType := make(map[SuggestionType]*TypeBreakdown)
	var successes int
	for _, o := range fl.outcomes {
		report.ActualSavings += o.ActualSaving
		if projected, ok := fl.projected[o.SuggestionID]; ok {
			report.ProjectedSavings += projected
		}
		if o.Success {
			successes++
		}

		st := fl.types[o.SuggestionID]
		tb, ok := byType[st]
		if !ok {
			tb = &TypeBreakdown{Type: string(st)}
			byType[st] = tb
		}
		tb.Count++
		if o.Success {
			tb.SuccessCount++
		}
		tb.ActualTotal += o.ActualSaving
		if p, ok := fl.projected[o.SuggestionID]; ok {
			tb.ProjectedTotal += p
		}
	}

	report.SuccessRate = float64(successes) / float64(len(fl.outcomes))
	for _, tb := range byType {
		report.PerTypeBreakdown = append(report.PerTypeBreakdown, *tb)
	}
	return report
}

// AutoTuner wraps Engine, AdaptiveOptimizer and a feedback loop to
// analyse workflows, dry-run suggestions and apply them.
type AutoTuner struct {
	engine   *Engine
	adaptive *AdaptiveOptimizer
	feedback *FeedbackLoop
}

// NewAutoTuner creates a new AutoTuner.
func NewAutoTuner(engine *Engine, adaptive *AdaptiveOptimizer) *AutoTuner {
	return &AutoTuner{
		engine:   engine,
		adaptive: adaptive,
		feedback: NewFeedbackLoop(),
	}
}

// DryRun analyses a workflow and simulates applying suggestions without changes.
func (at *AutoTuner) DryRun(ctx context.Context, workflowID string) (*DryRunResult, error) {
	analysis, err := at.engine.Analyze(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("analysis failed: %w", err)
	}

	result := &DryRunResult{
		WorkflowID:      workflowID,
		SuggestionCount: len(analysis.Suggestions),
		AnalyzedAt:      time.Now().UTC(),
	}

	for _, s := range analysis.Suggestions {
		result.Changes = append(result.Changes, DryRunChange{
			SuggestionID:    s.ID,
			Type:            string(s.Type),
			StepID:          s.StepID,
			Title:           s.Title,
			CurrentValue:    s.CurrentValue,
			SuggestedValue:  s.SuggestedValue,
			ProjectedSaving: s.EstimatedSaving,
			Confidence:      s.Confidence,
		})
		result.TotalProjected += s.EstimatedSaving
	}

	return result, nil
}

// Apply applies specific suggestions by ID.
func (at *AutoTuner) Apply(ctx context.Context, workflowID string, suggestionIDs []string) (*ApplyResult, error) {
	analysis, err := at.engine.Analyze(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("analysis failed: %w", err)
	}

	wanted := make(map[string]bool, len(suggestionIDs))
	for _, id := range suggestionIDs {
		wanted[id] = true
	}

	result := &ApplyResult{
		WorkflowID: workflowID,
		AppliedAt:  time.Now().UTC(),
	}

	for _, s := range analysis.Suggestions {
		if !wanted[s.ID] {
			continue
		}
		applied := at.applySuggestion(s)
		result.Applied = append(result.Applied, applied)
		if applied.Status == StatusApplied {
			result.TotalSaving += s.EstimatedSaving
			at.feedback.track(s)
		}
	}

	// Mark any requested IDs that weren't found
	for _, id := range suggestionIDs {
		found := false
		for _, a := range result.Applied {
			if a.SuggestionID == id {
				found = true
				break
			}
		}
		if !found {
			result.Applied = append(result.Applied, AppliedSuggestion{
				SuggestionID: id,
				Status:       StatusSkipped,
				Message:      "suggestion not found in current analysis",
			})
		}
	}

	return result, nil
}

// AutoApply applies all suggestions above a confidence threshold.
func (at *AutoTuner) AutoApply(ctx context.Context, workflowID string, minConfidence float64) (*ApplyResult, error) {
	analysis, err := at.engine.Analyze(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("analysis failed: %w", err)
	}

	result := &ApplyResult{
		WorkflowID: workflowID,
		AppliedAt:  time.Now().UTC(),
	}

	for _, s := range analysis.Suggestions {
		if s.Confidence < minConfidence {
			result.Applied = append(result.Applied, AppliedSuggestion{
				SuggestionID: s.ID,
				Status:       StatusSkipped,
				Message:      fmt.Sprintf("confidence %.2f below threshold %.2f", s.Confidence, minConfidence),
			})
			continue
		}
		applied := at.applySuggestion(s)
		result.Applied = append(result.Applied, applied)
		if applied.Status == StatusApplied {
			result.TotalSaving += s.EstimatedSaving
			at.feedback.track(s)
		}
	}

	return result, nil
}

// Feedback returns the feedback loop for recording outcomes.
func (at *AutoTuner) Feedback() *FeedbackLoop { return at.feedback }

// applySuggestion simulates applying a suggestion. In a production system this
// would mutate workflow configuration; here it records the intent.
func (at *AutoTuner) applySuggestion(s Suggestion) AppliedSuggestion {
	switch s.Type {
	case SuggestionModelDowngrade, SuggestionTimeoutTuning,
		SuggestionRetryStrategy, SuggestionBudgetAdjustment,
		SuggestionParallelism, SuggestionCostReduction:
		return AppliedSuggestion{
			SuggestionID: s.ID,
			Status:       StatusApplied,
			Message:      fmt.Sprintf("applied: %s", s.Title),
		}
	default:
		return AppliedSuggestion{
			SuggestionID: s.ID,
			Status:       StatusSkipped,
			Message:      fmt.Sprintf("unknown suggestion type: %s", s.Type),
		}
	}
}
