package engine

import (
	"fmt"

	"github.com/foundry-ai/foundry/internal/model"
)

// TransitionExecution validates and applies an execution state transition.
func TransitionExecution(exec *model.Execution, to model.ExecutionStatus) error {
	if !exec.CanTransition(to) {
		return fmt.Errorf("invalid execution transition from %s to %s", exec.Status, to)
	}
	return exec.Transition(to)
}

// TransitionStep validates and applies a step state transition.
func TransitionStep(se *model.StepExecution, to model.StepStatus) error {
	if !se.CanTransitionStep(to) {
		return fmt.Errorf("invalid step transition from %s to %s", se.Status, to)
	}
	return se.TransitionStep(to)
}

// IsTerminal returns true if the execution status is terminal.
func IsTerminal(status model.ExecutionStatus) bool {
	switch status {
	case model.ExecutionCompleted, model.ExecutionFailed, model.ExecutionCancelled:
		return true
	}
	return false
}

// IsStepTerminal returns true if the step status is terminal.
func IsStepTerminal(status model.StepStatus) bool {
	switch status {
	case model.StepCompleted, model.StepFailed, model.StepSkipped, model.StepCancelled:
		return true
	}
	return false
}
