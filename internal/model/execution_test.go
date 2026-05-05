package model

import (
	"testing"
)

func TestNewExecution(t *testing.T) {
	t.Parallel()
	exec := NewExecution("wf-1", 10.0, []byte(`{"key":"value"}`))

	if exec.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if exec.WorkflowID != "wf-1" {
		t.Fatalf("expected WorkflowID wf-1, got %s", exec.WorkflowID)
	}
	if exec.Status != ExecutionPending {
		t.Fatalf("expected status pending, got %s", exec.Status)
	}
	if exec.CostBudget != 10.0 {
		t.Fatalf("expected cost budget 10.0, got %f", exec.CostBudget)
	}
	if exec.TotalCost != 0 {
		t.Fatalf("expected total cost 0, got %f", exec.TotalCost)
	}
	if exec.StartedAt != nil {
		t.Fatal("expected nil StartedAt")
	}
	if exec.CompletedAt != nil {
		t.Fatal("expected nil CompletedAt")
	}
	if exec.CreatedAt.IsZero() {
		t.Fatal("expected non-zero CreatedAt")
	}
	if exec.UpdatedAt.IsZero() {
		t.Fatal("expected non-zero UpdatedAt")
	}
	if string(exec.Input) != `{"key":"value"}` {
		t.Fatalf("unexpected input: %s", exec.Input)
	}
}

func TestNewStepExecution(t *testing.T) {
	t.Parallel()
	se := NewStepExecution("exec-1", "step-1")

	if se.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if se.ExecutionID != "exec-1" {
		t.Fatalf("expected ExecutionID exec-1, got %s", se.ExecutionID)
	}
	if se.StepID != "step-1" {
		t.Fatalf("expected StepID step-1, got %s", se.StepID)
	}
	if se.Status != StepPending {
		t.Fatalf("expected status pending, got %s", se.Status)
	}
	if se.Attempt != 1 {
		t.Fatalf("expected attempt 1, got %d", se.Attempt)
	}
	if se.StartedAt != nil {
		t.Fatal("expected nil StartedAt")
	}
	if se.CompletedAt != nil {
		t.Fatal("expected nil CompletedAt")
	}
	if se.CreatedAt.IsZero() {
		t.Fatal("expected non-zero CreatedAt")
	}
}

func TestExecution_Transition_ValidTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from ExecutionStatus
		to   ExecutionStatus
	}{
		{"pending to running", ExecutionPending, ExecutionRunning},
		{"running to completed", ExecutionRunning, ExecutionCompleted},
		{"running to failed", ExecutionRunning, ExecutionFailed},
		{"running to cancelled", ExecutionRunning, ExecutionCancelled},
		{"running to suspended", ExecutionRunning, ExecutionSuspended},
		{"suspended to running", ExecutionSuspended, ExecutionRunning},
		{"suspended to cancelled", ExecutionSuspended, ExecutionCancelled},
		{"pending to cancelled", ExecutionPending, ExecutionCancelled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exec := &Execution{Status: tt.from}
			err := exec.Transition(tt.to)
			if err != nil {
				t.Fatalf("expected valid transition %s -> %s, got error: %v", tt.from, tt.to, err)
			}
			if exec.Status != tt.to {
				t.Fatalf("expected status %s, got %s", tt.to, exec.Status)
			}
		})
	}
}

func TestExecution_Transition_InvalidTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from ExecutionStatus
		to   ExecutionStatus
	}{
		{"completed to running", ExecutionCompleted, ExecutionRunning},
		{"failed to running", ExecutionFailed, ExecutionRunning},
		{"pending to completed", ExecutionPending, ExecutionCompleted},
		{"cancelled to running", ExecutionCancelled, ExecutionRunning},
		{"completed to failed", ExecutionCompleted, ExecutionFailed},
		{"failed to completed", ExecutionFailed, ExecutionCompleted},
		{"pending to failed", ExecutionPending, ExecutionFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exec := &Execution{Status: tt.from}
			err := exec.Transition(tt.to)
			if err == nil {
				t.Fatalf("expected error for transition %s -> %s, got nil", tt.from, tt.to)
			}
			if exec.Status != tt.from {
				t.Fatalf("expected status to remain %s, got %s", tt.from, exec.Status)
			}
		})
	}
}

func TestExecution_Transition_SetsStartedAt(t *testing.T) {
	t.Parallel()
	exec := NewExecution("wf-1", 0, nil)
	if exec.StartedAt != nil {
		t.Fatal("expected nil StartedAt before transition")
	}
	if err := exec.Transition(ExecutionRunning); err != nil {
		t.Fatal(err)
	}
	if exec.StartedAt == nil {
		t.Fatal("expected StartedAt to be set after transition to running")
	}
}

func TestExecution_Transition_SetsCompletedAt(t *testing.T) {
	t.Parallel()
	terminal := []ExecutionStatus{ExecutionCompleted, ExecutionFailed, ExecutionCancelled}
	for _, status := range terminal {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			exec := &Execution{Status: ExecutionRunning}
			if err := exec.Transition(status); err != nil {
				t.Fatal(err)
			}
			if exec.CompletedAt == nil {
				t.Fatalf("expected CompletedAt to be set for terminal status %s", status)
			}
		})
	}
}

func TestStepExecution_TransitionStep_ValidTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from StepStatus
		to   StepStatus
	}{
		{"pending to ready", StepPending, StepReady},
		{"pending to skipped", StepPending, StepSkipped},
		{"pending to cancelled", StepPending, StepCancelled},
		{"ready to running", StepReady, StepRunning},
		{"ready to cancelled", StepReady, StepCancelled},
		{"running to completed", StepRunning, StepCompleted},
		{"running to failed", StepRunning, StepFailed},
		{"running to suspended", StepRunning, StepSuspended},
		{"running to cancelled", StepRunning, StepCancelled},
		{"suspended to running", StepSuspended, StepRunning},
		{"suspended to cancelled", StepSuspended, StepCancelled},
		{"failed to ready (retry)", StepFailed, StepReady},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			se := &StepExecution{Status: tt.from}
			err := se.TransitionStep(tt.to)
			if err != nil {
				t.Fatalf("expected valid transition %s -> %s, got error: %v", tt.from, tt.to, err)
			}
			if se.Status != tt.to {
				t.Fatalf("expected status %s, got %s", tt.to, se.Status)
			}
		})
	}
}

func TestStepExecution_TransitionStep_InvalidTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		from StepStatus
		to   StepStatus
	}{
		{"completed to running", StepCompleted, StepRunning},
		{"skipped to running", StepSkipped, StepRunning},
		{"cancelled to running", StepCancelled, StepRunning},
		{"pending to running (skip ready)", StepPending, StepRunning},
		{"pending to completed", StepPending, StepCompleted},
		{"ready to completed (skip running)", StepReady, StepCompleted},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			se := &StepExecution{Status: tt.from}
			err := se.TransitionStep(tt.to)
			if err == nil {
				t.Fatalf("expected error for transition %s -> %s, got nil", tt.from, tt.to)
			}
			if se.Status != tt.from {
				t.Fatalf("expected status to remain %s, got %s", tt.from, se.Status)
			}
		})
	}
}

func TestStepExecution_TransitionStep_SetsStartedAt(t *testing.T) {
	t.Parallel()
	se := &StepExecution{Status: StepReady}
	if err := se.TransitionStep(StepRunning); err != nil {
		t.Fatal(err)
	}
	if se.StartedAt == nil {
		t.Fatal("expected StartedAt to be set after transition to running")
	}
}

func TestStepExecution_TransitionStep_SetsCompletedAt(t *testing.T) {
	t.Parallel()
	terminal := []StepStatus{StepCompleted, StepFailed, StepCancelled}
	for _, status := range terminal {
		t.Run(string(status), func(t *testing.T) {
			se := &StepExecution{Status: StepRunning}
			if err := se.TransitionStep(status); err != nil {
				t.Fatal(err)
			}
			if se.CompletedAt == nil {
				t.Fatalf("expected CompletedAt to be set for terminal status %s", status)
			}
		})
	}
}

func TestExecution_CanTransition(t *testing.T) {
	t.Parallel()
	exec := &Execution{Status: ExecutionPending}
	if !exec.CanTransition(ExecutionRunning) {
		t.Fatal("expected pending -> running to be valid")
	}
	if exec.CanTransition(ExecutionCompleted) {
		t.Fatal("expected pending -> completed to be invalid")
	}
}

func TestExecution_CanTransition_UnknownStatus(t *testing.T) {
	t.Parallel()
	exec := &Execution{Status: ExecutionStatus("bogus")}
	if exec.CanTransition(ExecutionRunning) {
		t.Fatal("expected unknown status to reject all transitions")
	}
}

func TestStepExecution_CanTransitionStep(t *testing.T) {
	t.Parallel()
	se := &StepExecution{Status: StepPending}
	if !se.CanTransitionStep(StepReady) {
		t.Fatal("expected pending -> ready to be valid")
	}
	if se.CanTransitionStep(StepCompleted) {
		t.Fatal("expected pending -> completed to be invalid")
	}
}

func TestStepExecution_CanTransitionStep_UnknownStatus(t *testing.T) {
	t.Parallel()
	se := &StepExecution{Status: StepStatus("bogus")}
	if se.CanTransitionStep(StepRunning) {
		t.Fatal("expected unknown status to reject all transitions")
	}
}

func TestExecution_Transition_UnknownStatus(t *testing.T) {
	t.Parallel()
	exec := &Execution{Status: ExecutionStatus("bogus")}
	err := exec.Transition(ExecutionRunning)
	if err == nil {
		t.Fatal("expected error for unknown source status")
	}
}

func TestStepExecution_TransitionStep_UnknownStatus(t *testing.T) {
	t.Parallel()
	se := &StepExecution{Status: StepStatus("bogus")}
	err := se.TransitionStep(StepRunning)
	if err == nil {
		t.Fatal("expected error for unknown source status")
	}
}
