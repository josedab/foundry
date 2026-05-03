package replay

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ReplayMode determines how a replay is performed.
type ReplayMode string

const (
	ReplayModeExact ReplayMode = "exact"  // replay with original inputs
	ReplayModeFork  ReplayMode = "fork"   // fork with mutated inputs
)

// ReplayRequest specifies parameters for replaying an execution.
type ReplayRequest struct {
	ExecutionID     string            `json:"execution_id"`
	FromStepID      string            `json:"from_step_id,omitempty"`
	Mode            ReplayMode        `json:"mode"`
	MutatedInputs   map[string]json.RawMessage `json:"mutated_inputs,omitempty"` // stepID → new input
	SkipSteps       []string          `json:"skip_steps,omitempty"`
}

// ReplayResult contains the result of a replay operation.
type ReplayResult struct {
	ID              string           `json:"id"`
	OriginalExecID  string           `json:"original_execution_id"`
	NewExecutionID  string           `json:"new_execution_id"`
	Mode            ReplayMode       `json:"mode"`
	FromStepID      string           `json:"from_step_id,omitempty"`
	MutatedSteps    []string         `json:"mutated_steps,omitempty"`
	Status          string           `json:"status"`
	CreatedAt       time.Time        `json:"created_at"`
}

// BranchComparison compares two execution branches.
type BranchComparison struct {
	OriginalExecID string            `json:"original_execution_id"`
	BranchExecID   string            `json:"branch_execution_id"`
	StepDiffs      []StepDiff        `json:"step_diffs"`
	CostDiff       float64           `json:"cost_diff_usd"`
	DurationDiff   int64             `json:"duration_diff_ms"`
	Summary        string            `json:"summary"`
}

// StepDiff compares a single step between original and branch executions.
type StepDiff struct {
	StepID          string          `json:"step_id"`
	OriginalStatus  string          `json:"original_status"`
	BranchStatus    string          `json:"branch_status"`
	OriginalOutput  json.RawMessage `json:"original_output,omitempty"`
	BranchOutput    json.RawMessage `json:"branch_output,omitempty"`
	OutputChanged   bool            `json:"output_changed"`
	CostDiff        float64         `json:"cost_diff_usd"`
	DurationDiff    int64           `json:"duration_diff_ms"`
}

// ReplayManager handles replay, fork, and comparison operations.
type ReplayManager struct {
	engine  *Engine
	debugger *Debugger
	replays  map[string]*ReplayResult // replayID → result
}

// NewReplayManager creates a new replay manager.
func NewReplayManager(engine *Engine, debugger *Debugger) *ReplayManager {
	return &ReplayManager{
		engine:  engine,
		debugger: debugger,
		replays: make(map[string]*ReplayResult),
	}
}

// CreateReplay creates a replay/fork request and returns the result metadata.
func (m *ReplayManager) CreateReplay(ctx context.Context, req ReplayRequest) (*ReplayResult, error) {
	if req.ExecutionID == "" {
		return nil, fmt.Errorf("execution_id is required")
	}
	if req.Mode == "" {
		req.Mode = ReplayModeExact
	}

	// Verify the original execution has snapshots
	timeline, err := m.engine.GetTimeline(ctx, req.ExecutionID)
	if err != nil {
		return nil, fmt.Errorf("loading original execution timeline: %w", err)
	}
	if len(timeline.Snapshots) == 0 {
		return nil, fmt.Errorf("no snapshots found for execution %s", req.ExecutionID)
	}

	result := &ReplayResult{
		ID:             uuid.New().String(),
		OriginalExecID: req.ExecutionID,
		NewExecutionID: uuid.New().String(),
		Mode:           req.Mode,
		FromStepID:     req.FromStepID,
		Status:         "created",
		CreatedAt:      time.Now().UTC(),
	}

	if req.Mode == ReplayModeFork && len(req.MutatedInputs) > 0 {
		for stepID := range req.MutatedInputs {
			result.MutatedSteps = append(result.MutatedSteps, stepID)
		}
	}

	m.replays[result.ID] = result
	return result, nil
}

// GetReplay returns a replay result by ID.
func (m *ReplayManager) GetReplay(id string) (*ReplayResult, error) {
	result, ok := m.replays[id]
	if !ok {
		return nil, fmt.Errorf("replay %s not found", id)
	}
	return result, nil
}

// CompareBranches compares outputs between an original execution and a branch.
func (m *ReplayManager) CompareBranches(ctx context.Context, originalExecID, branchExecID string) (*BranchComparison, error) {
	origTimeline, err := m.engine.GetTimeline(ctx, originalExecID)
	if err != nil {
		return nil, fmt.Errorf("loading original timeline: %w", err)
	}
	branchTimeline, err := m.engine.GetTimeline(ctx, branchExecID)
	if err != nil {
		return nil, fmt.Errorf("loading branch timeline: %w", err)
	}

	comparison := &BranchComparison{
		OriginalExecID: originalExecID,
		BranchExecID:   branchExecID,
		CostDiff:       branchTimeline.TotalCost - origTimeline.TotalCost,
		DurationDiff:   branchTimeline.Duration.Milliseconds() - origTimeline.Duration.Milliseconds(),
	}

	// Index snapshots by stepID for comparison
	origSteps := indexSnapshotsByStep(origTimeline.Snapshots)
	branchSteps := indexSnapshotsByStep(branchTimeline.Snapshots)

	allSteps := make(map[string]bool)
	for k := range origSteps {
		allSteps[k] = true
	}
	for k := range branchSteps {
		allSteps[k] = true
	}

	changedCount := 0
	for stepID := range allSteps {
		origSnap := origSteps[stepID]
		branchSnap := branchSteps[stepID]

		diff := StepDiff{StepID: stepID}

		if origSnap != nil {
			diff.OriginalStatus = origSnap.StepStatus
			diff.OriginalOutput = origSnap.StepOutput
		}
		if branchSnap != nil {
			diff.BranchStatus = branchSnap.StepStatus
			diff.BranchOutput = branchSnap.StepOutput
		}

		if origSnap != nil && branchSnap != nil {
			diff.OutputChanged = string(origSnap.StepOutput) != string(branchSnap.StepOutput)
			diff.CostDiff = branchSnap.StepCost - origSnap.StepCost
		} else {
			diff.OutputChanged = true
		}

		if diff.OutputChanged {
			changedCount++
		}

		comparison.StepDiffs = append(comparison.StepDiffs, diff)
	}

	comparison.Summary = fmt.Sprintf("%d/%d steps changed, cost diff: $%.4f",
		changedCount, len(allSteps), comparison.CostDiff)

	return comparison, nil
}

func indexSnapshotsByStep(snapshots []Snapshot) map[string]*Snapshot {
	result := make(map[string]*Snapshot)
	for i := range snapshots {
		s := &snapshots[i]
		if s.Phase == "after_step" {
			result[s.StepID] = s
		}
	}
	return result
}
