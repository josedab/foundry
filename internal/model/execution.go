package model

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ExecutionStatus represents the state of a workflow execution.
type ExecutionStatus string

const (
	ExecutionPending   ExecutionStatus = "pending"
	ExecutionRunning   ExecutionStatus = "running"
	ExecutionSuspended ExecutionStatus = "suspended"
	ExecutionCompleted ExecutionStatus = "completed"
	ExecutionFailed    ExecutionStatus = "failed"
	ExecutionCancelled ExecutionStatus = "cancelled"
)

// StepStatus represents the state of a step execution.
type StepStatus string

const (
	StepPending   StepStatus = "pending"
	StepReady     StepStatus = "ready"
	StepRunning   StepStatus = "running"
	StepSuspended StepStatus = "suspended"
	StepCompleted StepStatus = "completed"
	StepFailed    StepStatus = "failed"
	StepSkipped   StepStatus = "skipped"
	StepCancelled StepStatus = "cancelled"
)

// StepExecution tracks the execution of a single step.
type StepExecution struct {
	ID           string     `json:"id"`
	ExecutionID  string     `json:"execution_id"`
	StepID       string     `json:"step_id"`
	Status       StepStatus `json:"status"`
	Attempt      int        `json:"attempt"`
	ActualCost   float64    `json:"actual_cost"`
	Input        []byte     `json:"input,omitempty"`
	Output       []byte     `json:"output,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	// previousUpdatedAt holds the UpdatedAt value before the last Transition call,
	// used for optimistic locking in the store layer.
	previousUpdatedAt time.Time
}

// PreviousUpdatedAt returns the UpdatedAt value before the last Transition.
func (se *StepExecution) PreviousUpdatedAt() time.Time {
	return se.previousUpdatedAt
}

// ResetOptimisticLock clears the previous updated_at after a successful persist.
func (se *StepExecution) ResetOptimisticLock() {
	se.previousUpdatedAt = time.Time{}
}

// Execution represents a running instance of a workflow.
type Execution struct {
	ID          string          `json:"id"`
	WorkflowID  string          `json:"workflow_id"`
	Status      ExecutionStatus `json:"status"`
	TotalCost   float64         `json:"total_cost"`
	CostBudget  float64         `json:"cost_budget"`
	Input       []byte          `json:"input,omitempty"`
	Output      []byte          `json:"output,omitempty"`
	Steps       []StepExecution `json:"steps,omitempty"`
	StartedAt   *time.Time      `json:"started_at,omitempty"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`

	// previousUpdatedAt holds the UpdatedAt value before the last Transition call,
	// used for optimistic locking in the store layer.
	previousUpdatedAt time.Time
}

// PreviousUpdatedAt returns the UpdatedAt value before the last Transition.
func (e *Execution) PreviousUpdatedAt() time.Time {
	return e.previousUpdatedAt
}

// ResetOptimisticLock clears the previous updated_at after a successful persist.
func (e *Execution) ResetOptimisticLock() {
	e.previousUpdatedAt = time.Time{}
}

// NewExecution creates a new workflow execution.
func NewExecution(workflowID string, costBudget float64, input []byte) *Execution {
	now := time.Now().UTC()
	return &Execution{
		ID:         uuid.New().String(),
		WorkflowID: workflowID,
		Status:     ExecutionPending,
		CostBudget: costBudget,
		Input:      input,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// NewStepExecution creates a new step execution.
func NewStepExecution(executionID, stepID string) *StepExecution {
	now := time.Now().UTC()
	return &StepExecution{
		ID:          uuid.New().String(),
		ExecutionID: executionID,
		StepID:      stepID,
		Status:      StepPending,
		Attempt:     1,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// ValidExecutionTransitions maps each ExecutionStatus to the set of statuses it may
// transition to. Terminal states (completed, failed, cancelled) have no outgoing
// transitions. The scheduler and executor use this map to guard all state changes;
// any transition not listed here is rejected by Execution.Transition.
var ValidExecutionTransitions = map[ExecutionStatus][]ExecutionStatus{
	ExecutionPending:   {ExecutionRunning, ExecutionCancelled},
	ExecutionRunning:   {ExecutionSuspended, ExecutionCompleted, ExecutionFailed, ExecutionCancelled},
	ExecutionSuspended: {ExecutionRunning, ExecutionCancelled},
	ExecutionCompleted: {},
	ExecutionFailed:    {},
	ExecutionCancelled: {},
}

// ValidStepTransitions maps each StepStatus to the set of statuses it may
// transition to. Failed steps may return to ready (for retry). Terminal states
// (completed, skipped, cancelled) have no outgoing transitions. The executor
// uses this map to guard all step state changes via StepExecution.TransitionStep.
var ValidStepTransitions = map[StepStatus][]StepStatus{
	StepPending:   {StepReady, StepSkipped, StepCancelled},
	StepReady:     {StepRunning, StepCancelled},
	StepRunning:   {StepSuspended, StepCompleted, StepFailed, StepCancelled},
	StepSuspended: {StepRunning, StepCancelled},
	StepCompleted: {},
	StepFailed:    {StepReady}, // retry
	StepSkipped:   {},
	StepCancelled: {},
}

// CanTransition checks if a transition is valid for an execution.
func (e *Execution) CanTransition(to ExecutionStatus) bool {
	allowed, ok := ValidExecutionTransitions[e.Status]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == to {
			return true
		}
	}
	return false
}

// Transition moves an execution to a new status.
func (e *Execution) Transition(to ExecutionStatus) error {
	if !e.CanTransition(to) {
		return fmt.Errorf("invalid execution transition: %s -> %s", e.Status, to)
	}
	// Only capture on first transition since last persist to support chained transitions.
	if e.previousUpdatedAt.IsZero() {
		e.previousUpdatedAt = e.UpdatedAt
	}
	e.Status = to
	e.UpdatedAt = time.Now().UTC()
	now := time.Now().UTC()
	if to == ExecutionRunning && e.StartedAt == nil {
		e.StartedAt = &now
	}
	if to == ExecutionCompleted || to == ExecutionFailed || to == ExecutionCancelled {
		e.CompletedAt = &now
	}
	return nil
}

// CanTransitionStep checks if a step transition is valid.
func (se *StepExecution) CanTransitionStep(to StepStatus) bool {
	allowed, ok := ValidStepTransitions[se.Status]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == to {
			return true
		}
	}
	return false
}

// TransitionStep moves a step execution to a new status.
func (se *StepExecution) TransitionStep(to StepStatus) error {
	if !se.CanTransitionStep(to) {
		return fmt.Errorf("invalid step transition: %s -> %s", se.Status, to)
	}
	if se.previousUpdatedAt.IsZero() {
		se.previousUpdatedAt = se.UpdatedAt
	}
	se.Status = to
	se.UpdatedAt = time.Now().UTC()
	now := time.Now().UTC()
	if to == StepRunning && se.StartedAt == nil {
		se.StartedAt = &now
	}
	if to == StepCompleted || to == StepFailed || to == StepCancelled {
		se.CompletedAt = &now
	}
	return nil
}
