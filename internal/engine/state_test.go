package engine

import (
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestTransitionExecution_Valid(t *testing.T) {
	tests := []struct {
		name string
		from model.ExecutionStatus
		to   model.ExecutionStatus
	}{
		{"pending→running", model.ExecutionPending, model.ExecutionRunning},
		{"pending→cancelled", model.ExecutionPending, model.ExecutionCancelled},
		{"running→completed", model.ExecutionRunning, model.ExecutionCompleted},
		{"running→failed", model.ExecutionRunning, model.ExecutionFailed},
		{"running→cancelled", model.ExecutionRunning, model.ExecutionCancelled},
		{"running→suspended", model.ExecutionRunning, model.ExecutionSuspended},
		{"suspended→running", model.ExecutionSuspended, model.ExecutionRunning},
		{"suspended→cancelled", model.ExecutionSuspended, model.ExecutionCancelled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exec := &model.Execution{Status: tt.from}
			if err := TransitionExecution(exec, tt.to); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if exec.Status != tt.to {
				t.Errorf("expected status %s, got %s", tt.to, exec.Status)
			}
		})
	}
}

func TestTransitionExecution_Invalid(t *testing.T) {
	tests := []struct {
		name string
		from model.ExecutionStatus
		to   model.ExecutionStatus
	}{
		{"completed→running", model.ExecutionCompleted, model.ExecutionRunning},
		{"failed→running", model.ExecutionFailed, model.ExecutionRunning},
		{"cancelled→running", model.ExecutionCancelled, model.ExecutionRunning},
		{"completed→failed", model.ExecutionCompleted, model.ExecutionFailed},
		{"pending→completed", model.ExecutionPending, model.ExecutionCompleted},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exec := &model.Execution{Status: tt.from}
			if err := TransitionExecution(exec, tt.to); err == nil {
				t.Errorf("expected error for transition %s→%s", tt.from, tt.to)
			}
		})
	}
}

func TestIsTerminal(t *testing.T) {
	tests := []struct {
		status   model.ExecutionStatus
		terminal bool
	}{
		{model.ExecutionPending, false},
		{model.ExecutionRunning, false},
		{model.ExecutionSuspended, false},
		{model.ExecutionCompleted, true},
		{model.ExecutionFailed, true},
		{model.ExecutionCancelled, true},
		{model.ExecutionStatus("unknown"), false},
		{model.ExecutionStatus(""), false},
	}

	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			if got := IsTerminal(tt.status); got != tt.terminal {
				t.Errorf("IsTerminal(%s) = %v, want %v", tt.status, got, tt.terminal)
			}
		})
	}
}

func TestTransitionStep_Valid(t *testing.T) {
	tests := []struct {
		name string
		from model.StepStatus
		to   model.StepStatus
	}{
		{"pending→ready", model.StepPending, model.StepReady},
		{"pending→skipped", model.StepPending, model.StepSkipped},
		{"pending→cancelled", model.StepPending, model.StepCancelled},
		{"ready→running", model.StepReady, model.StepRunning},
		{"ready→cancelled", model.StepReady, model.StepCancelled},
		{"running→completed", model.StepRunning, model.StepCompleted},
		{"running→failed", model.StepRunning, model.StepFailed},
		{"running→suspended", model.StepRunning, model.StepSuspended},
		{"running→cancelled", model.StepRunning, model.StepCancelled},
		{"suspended→running", model.StepSuspended, model.StepRunning},
		{"failed→ready", model.StepFailed, model.StepReady},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			se := &model.StepExecution{Status: tt.from}
			if err := TransitionStep(se, tt.to); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if se.Status != tt.to {
				t.Errorf("expected status %s, got %s", tt.to, se.Status)
			}
		})
	}
}

func TestTransitionStep_Invalid(t *testing.T) {
	tests := []struct {
		name string
		from model.StepStatus
		to   model.StepStatus
	}{
		{"completed→running", model.StepCompleted, model.StepRunning},
		{"skipped→running", model.StepSkipped, model.StepRunning},
		{"cancelled→running", model.StepCancelled, model.StepRunning},
		{"pending→completed", model.StepPending, model.StepCompleted},
		{"ready→completed", model.StepReady, model.StepCompleted},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			se := &model.StepExecution{Status: tt.from}
			if err := TransitionStep(se, tt.to); err == nil {
				t.Errorf("expected error for step transition %s→%s", tt.from, tt.to)
			}
		})
	}
}

func TestIsStepTerminal(t *testing.T) {
	tests := []struct {
		status   model.StepStatus
		terminal bool
	}{
		{model.StepPending, false},
		{model.StepReady, false},
		{model.StepRunning, false},
		{model.StepSuspended, false},
		{model.StepCompleted, true},
		{model.StepFailed, true},
		{model.StepSkipped, true},
		{model.StepCancelled, true},
		{model.StepStatus("unknown"), false},
		{model.StepStatus(""), false},
	}

	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			if got := IsStepTerminal(tt.status); got != tt.terminal {
				t.Errorf("IsStepTerminal(%s) = %v, want %v", tt.status, got, tt.terminal)
			}
		})
	}
}

func TestTransitionExecution_UnknownFromStatus(t *testing.T) {
	exec := &model.Execution{Status: model.ExecutionStatus("bogus")}
	if err := TransitionExecution(exec, model.ExecutionRunning); err == nil {
		t.Error("expected error for unknown source status")
	}
}

func TestTransitionStep_UnknownFromStatus(t *testing.T) {
	se := &model.StepExecution{Status: model.StepStatus("bogus")}
	if err := TransitionStep(se, model.StepRunning); err == nil {
		t.Error("expected error for unknown source status")
	}
}
